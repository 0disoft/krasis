package transport

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

// Local dispatch barrier. Never accepted as a wire message kind.
const MessageMotionLost MessageKind = 248
const checkpointSize = 16 + 5*8
const repairTag byte = 0xf5
const (
	requestPath byte = 0x51 + iota
	acceptPath
	readyPath
	commitPath
)

type pathRepair struct {
	address    *motionAddress
	ctx        context.Context
	cancel     context.CancelFunc
	open       func(context.Context, string) (*PeerConnection, error)
	current    atomic.Pointer[PeerConnection]
	applied    atomic.Uint64
	mu         sync.Mutex // excludes secondary writes while changing generation
	generation uint64
	// The primary reader hands its state to the dispatcher for exactly one
	// failed marker. The resume channel hands it back before the next read.
	waiting, retrying bool
	resume            chan error
	parked            []Frame
}

func motionDisconnected(err error) bool {
	var op *net.OpError
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) || errors.As(err, &op) && !op.Timeout()
}
func (c *PeerConnection) currentMotion() *PeerConnection {
	if c.repair != nil {
		return c.repair.current.Load()
	}
	return c.motion
}
func (c *PeerConnection) readPrimary() (Frame, error) {
	if r := c.repair; r != nil && len(r.parked) > 0 {
		f := r.parked[0]
		r.parked[0] = Frame{}
		r.parked = r.parked[1:]
		return f, nil
	}
	return c.reader.ReadFrame()
}

// Bind the peer's applied prefix, including the reliable event counter,
// to the next path. Do not transmit coordinates or input bodies here.
func (s inputV4Stream) checkpoint(next uint64) []byte {
	data := make([]byte, checkpointSize)
	copy(data, s.reference[:])
	for i, v := range [...]uint64{s.entry, next, s.event, s.position, s.sequence} {
		binary.BigEndian.PutUint64(data[16+i*8:], v)
	}
	return data
}

func (s inputV4Stream) receiveBase(stream control.InputStream, applied uint64) (inputV4Stream, error) {
	if stream.NextSequence == 0 || stream.SessionID == "" || stream.Epoch == "" || s.position != applied || s.buttons != 0 {
		return s, ErrInvalidFrame
	}
	if s.session != stream.SessionID || s.epoch != stream.Epoch {
		if stream.NextSequence != 1 || s.entry == ^uint64(0) {
			return s, ErrInvalidFrame
		}
		ref, err := s.sessionReference(stream.SessionID, stream.Epoch)
		if err != nil {
			return s, err
		}
		s.entry++
		s.reference, s.sequence = ref, 0
	}
	if s.sequence+1 != stream.NextSequence {
		return s, ErrInvalidFrame
	}
	return s, nil
}

func (s inputV4Stream) sendBase(confirmed uint64) (inputV4Stream, error) {
	if s.buttons != 0 || s.position <= confirmed || s.position-confirmed > s.sequence {
		return s, ErrInvalidFrame
	}
	s.sequence -= s.position - confirmed
	s.position = confirmed
	return s, nil
}

func (c *PeerConnection) RecoverMotion(ctx context.Context, stream control.InputStream) (err error) {
	r := c.repair
	if r == nil || !r.waiting {
		return ErrInvalidFrame
	}
	defer func() { r.resume <- err }()
	return c.replacePath(ctx, &stream, nil)
}
func (c *PeerConnection) answerRepair(f Frame) error {
	if c.ranges == nil || c.ranges.credits == nil {
		return ErrInvalidFrame
	}
	return c.replacePath(c.repair.ctx, nil, f.Payload)
}

func (c *PeerConnection) replacePath(parent context.Context, stream *control.InputStream, request []byte) error {
	r := c.repair
	ctx, cancel := context.WithTimeout(parent, FrameWriteTimeout)
	defer cancel()
	stop := context.AfterFunc(r.ctx, cancel)
	defer stop()
	c.entry.mu.Lock()
	probing := c.entry.ready != nil
	c.entry.mu.Unlock()
	if probing {
		return ErrInvalidFrame
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.ctx.Done():
		return ErrInvalidFrame
	case <-c.writeGate:
	}
	defer func() { c.writeGate <- struct{}{} }()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || ctx.Err() != nil || r.generation == ^uint64(0) || c.entry.pending != nil {
		return ErrInvalidFrame
	}
	next := r.generation + 1
	var base inputV4Stream
	var err error
	if stream != nil {
		base, err = c.inputIn.receiveBase(*stream, r.applied.Load())
	} else {
		credits := c.ranges.credits
		credits.mu.Lock()
		base, err = c.inputOut.sendBase(credits.confirmed)
		credits.mu.Unlock()
	}
	if err != nil {
		return err
	}
	proof := base.checkpoint(next)
	frame := func(phase byte) Frame {
		return Frame{Kind: MessageControl, Payload: append([]byte{repairTag, phase}, proof...)}
	}
	if stream == nil && !bytes.Equal(request, frame(requestPath).Payload) {
		return ErrInvalidFrame
	}
	deadline, _ := ctx.Deadline()
	if err = c.connection.SetDeadline(deadline); err != nil {
		return err
	}
	defer c.connection.SetDeadline(time.Time{})
	// Do not re-enter WriteFrameContext: this exchange owns both the reader
	// and write gate. Heartbeats and later move markers keep their FIFO order.
	expect := func(phase byte) error {
		for {
			f, e := c.reader.ReadFrame()
			if e != nil {
				return e
			}
			if f.Kind == MessageControl && bytes.Equal(f.Payload, frame(phase).Payload) {
				return nil
			}
			if phase != acceptPath || len(f.Payload) > heartbeatHeaderSize+maxIdentifierSize || len(r.parked) >= (motionSlots+2)*motionWindow ||
				!(f.Kind == MessageHeartbeat || f.Kind == MessageInput && len(f.Payload) == 1 && f.Payload[0] == 4) {
				return ErrInvalidFrame
			}
			r.parked = append(r.parked, f)
		}
	}
	if stream != nil {
		if err = c.writer.WriteFrame(frame(requestPath)); err != nil {
			return err
		}
		if err = expect(acceptPath); err != nil {
			return err
		}
	} else if err = c.writer.WriteFrame(frame(acceptPath)); err != nil {
		return err
	}
	// Reauthenticate through the original reviewed endpoint. A generation
	// agreement on the new TLS connection alone never authorizes a switch.
	candidate, err := r.open(ctx, hex.EncodeToString(proof))
	if err != nil {
		return err
	}
	if candidate == nil {
		return ErrPeerAuthentication
	}
	installed := false
	defer func() {
		if !installed {
			candidate.Close()
		}
	}()
	if candidate.peer != c.peer || candidate.connection == c.connection || candidate.connection == r.current.Load().connection ||
		candidate.inputIn == nil || candidate.inputOut == nil || candidate.inputIn.binding != c.inputIn.binding || candidate.inputOut.binding != c.inputOut.binding {
		return ErrPeerAuthentication
	}
	if stream != nil {
		if err = c.writer.WriteFrame(frame(readyPath)); err != nil {
			return err
		}
		if err = expect(commitPath); err != nil {
			return err
		}
	} else {
		if err = expect(readyPath); err != nil {
			return err
		}
		if err = c.writer.WriteFrame(frame(commitPath)); err != nil {
			return err
		}
	}
	if r.ctx.Err() != nil || ctx.Err() != nil {
		return ErrInvalidFrame
	}
	old := r.current.Swap(candidate)
	installed = true
	r.generation = next
	if r.address != nil {
		r.address.installed.Store(false)
		r.address.discard()
	}
	c.inputIn.path, c.inputOut.path = next, next
	old.Close()
	if stream == nil {
		return c.ranges.credits.resend(candidate, base, next, deadline, c.entry)
	}
	return nil
}

// Only complete, still outstanding button-free records from the mutually
// agreed prefix are eligible. No event, click, drag or prior TLS frame is replayed.
func (c *motionCredits) resend(dst *PeerConnection, base inputV4Stream, next uint64, deadline time.Time, entry *entryConfirmation) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := dst.connection.SetWriteDeadline(deadline); err != nil {
		return err
	}
	if err := c.repack(base, next, time.Now()); err != nil {
		return err
	}
	for i := 0; i < c.size; i++ {
		data := c.pending[i].data
		if err := dst.writer.WriteFrame(Frame{Kind: MessageInput, Payload: data}); err != nil {
			return err
		}
	}
	if c.size > 0 {
		entry.mu.Lock()
		entry.sentRange = extentOf(c.pending[c.size-1].data)
		entry.mu.Unlock()
	}
	return nil
}

// Rebuild the unconfirmed suffix under the credit lock. Never merge across
// a primary marker barrier. Keep the oldest deadline and one receipt per
// replacement, so neither the old path nor a partial reply earns credit.
func (c *motionCredits) repack(base inputV4Stream, next uint64, now time.Time) error {
	var out [motionSlots]sentMotion
	n := 0
	for i := 0; i < c.size; i++ {
		m := c.pending[(c.head+i)%motionSlots]
		r := m.result
		if r.Binding != base.reference || r.Entry != base.entry || r.Event != base.event || r.First != base.position+1 || r.Path != next-1 || now.Sub(m.at) >= FrameWriteTimeout {
			return ErrInvalidFrame
		}
		base.position = r.Last
		r.Path = next
		if n > 0 && !m.start && r.Last-out[n-1].result.First < motionWindow {
			prev := &out[n-1]
			if !prev.result.extend(r) {
				return ErrInvalidFrame
			}
			// Each wire record ends in its earlier deltas, oldest first.
			// Retain the final envelope and prepend the previous path to its tail.
			a, b := prev.data, m.data
			aEnd := len(a) - 8*int(r.First-prev.result.First-1)
			bEnd := len(b) - 8*int(r.Last-r.First)
			joined := make([]byte, 0, len(b)+len(a)-aEnd+8)
			joined = append(joined, b[:bEnd]...)
			copy(joined[49:73], a[49:73])
			joined = append(joined, a[aEnd:]...)
			joined = append(joined, a[inputV4Header+16:inputV4Header+24]...)
			prev.data = append(joined, b[bEnd:]...)
		} else {
			m.result = r
			m.data = bytes.Clone(m.data)
			out[n] = m
			n++
		}
		binary.BigEndian.PutUint64(out[n-1].data[25:], next)
	}
	c.pending, c.head, c.size = out, 0, n
	return nil
}
