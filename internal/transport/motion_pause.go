package transport

import (
	"bytes"
	"context"
	"encoding/binary"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

const MessageMotionFence MessageKind = 247 // local ordered dispatch only
const pauseTag byte = 0xf7
const (
	pauseRequest byte = 0x71 + iota
	pauseFence
	pauseResume
	pauseConfirm
)

type MotionPause struct {
	end       *motionEnd
	c         *PeerConnection
	gate      control.MotionPause
	receiving atomic.Bool
	expired   atomic.Bool
	timer     *time.Timer
	fence     chan InputV4Result
	proof     chan []byte
	echo      chan []byte
	stream    control.InputStream
	binding   inputV4Stream
	resumed   chan struct{}
}

func (p *MotionPause) Gate() *control.MotionPause { return &p.gate }
func (p *MotionPause) Receiving() bool            { return p != nil && p.receiving.Load() }

// Stop runs after both the dispatcher and primary reader have joined.
func (p *MotionPause) Stop() {
	if p.timer != nil {
		p.timer.Stop()
	}
	if p.gate.Notify != nil {
		p.gate.Notify(false)
	}
}

func (p *MotionPause) start() error {
	if !p.gate.Set(true) {
		return ErrInvalidFrame
	}
	p.timer = time.AfterFunc(FrameWriteTimeout, func() {
		p.expired.Store(true)
		p.c.connection.NetConn().Close()
	})
	return nil
}
func (p *MotionPause) finish() error {
	if p.timer == nil || !p.timer.Stop() || p.expired.Load() {
		return ErrInvalidFrame
	}
	p.receiving.Store(false)
	if !p.gate.Set(false) {
		return ErrInvalidFrame
	}
	return nil
}

// The dispatcher joins this timer before settling the in-flight placement.
// Never interrupt or repeat a native call of unknown outcome.
func (p *MotionPause) Watch(ctx context.Context, path control.PointerPath) func() error {
	first := path.Envelope(0)
	done := make(chan error, 1)
	timer := time.AfterFunc(50*time.Millisecond, func() {
		if err := p.start(); err != nil {
			done <- err
			return
		}
		p.stream = control.InputStream{SessionID: first.SessionID, Epoch: first.Epoch, NextSequence: first.Sequence}
		p.receiving.Store(true)
		ref, err := p.binding.sessionReference(first.SessionID, first.Epoch)
		if err != nil {
			done <- err
			return
		}
		data := binary.BigEndian.AppendUint64([]byte{pauseTag, pauseRequest}, first.Sequence)
		data = append(data, ref[:]...)
		done <- p.c.WriteFrameContext(ctx, Frame{Kind: MessageControl, Payload: data})
	})
	return func() error {
		if timer.Stop() {
			return nil
		}
		return <-done
	}
}

func (p *MotionPause) handle(data []byte) (Frame, error) {
	c := p.c
	if len(data) < 2 {
		return Frame{}, ErrInvalidFrame
	}
	switch data[1] {
	case pauseRequest:
		if len(data) != 26 || c.ranges == nil || p.gate.Paused() {
			return Frame{}, ErrInvalidFrame
		}
		cr := c.ranges.credits
		cr.mu.Lock()
		if cr.size == 0 {
			cr.mu.Unlock()
			return Frame{}, ErrInvalidFrame
		}
		first := cr.pending[cr.head]
		seq := binary.BigEndian.Uint64(first.data[inputV4Header+4:]) - (first.result.Last - first.result.First)
		cr.mu.Unlock()
		if seq != binary.BigEndian.Uint64(data[2:]) || !bytes.Equal(first.result.Binding[:], data[10:]) {
			return Frame{}, ErrInvalidFrame
		}
		if err := p.start(); err != nil {
			return Frame{}, err
		}
		c.entry.mu.Lock()
		probing := c.entry.ready != nil
		c.entry.mu.Unlock()
		if probing {
			return Frame{}, ErrInvalidFrame
		}
		// Keep reading receipts even if a previously admitted movement
		// holds the write gate waiting for a free credit slot.
		select {
		case p.fence <- first.result:
			return Frame{}, nil
		default:
			return Frame{}, ErrInvalidFrame
		}
	case pauseFence:
		s := *c.inputIn
		if !p.Receiving() || s.buttons != 0 || c.entry.pending != nil || s.session != p.stream.SessionID || s.epoch != p.stream.Epoch || s.sequence < p.stream.NextSequence || !bytes.Equal(data[2:], s.checkpoint(max(1, s.path))) {
			return Frame{}, ErrInvalidFrame
		}
		return Frame{Kind: MessageMotionFence, Payload: data}, nil
	case pauseResume:
		var proof []byte
		select {
		case proof = <-p.proof:
		default:
			return Frame{}, ErrInvalidFrame
		}
		if !p.gate.Paused() || p.Receiving() || len(data) != 2+checkpointSize+8 || !bytes.Equal(data[2:2+checkpointSize], proof) {
			return Frame{}, ErrInvalidFrame
		}
		cr := c.ranges.credits
		cr.mu.Lock()
		drained := cr.size == 0 && cr.confirmed == binary.BigEndian.Uint64(proof[40:])
		cr.mu.Unlock()
		if !drained {
			return Frame{}, ErrInvalidFrame
		}
		data[1] = pauseConfirm
		if err := c.WriteFrameContext(c.repair.ctx, Frame{Kind: MessageControl, Payload: data}); err != nil {
			return Frame{}, err
		}
		return Frame{}, p.finish()
	case pauseConfirm:
		if !p.Receiving() || len(data) != 2+checkpointSize+8 {
			return Frame{}, ErrInvalidFrame
		}
		select {
		case p.echo <- data:
			// Do not decode the next click until the dispatcher has
			// matched the echoed coordinates and reopened admission.
			select {
			case <-p.resumed:
				return Frame{}, nil
			case <-c.repair.ctx.Done():
				return Frame{}, ErrInvalidFrame
			case <-time.After(FrameWriteTimeout):
				return Frame{}, context.DeadlineExceeded
			}
		default:
			return Frame{}, ErrInvalidFrame
		}
	}
	return Frame{}, ErrInvalidFrame
}

func (p *MotionPause) Resume(ctx context.Context, f Frame, read func(control.InputStream) (int32, int32, error)) error {
	if !p.Receiving() || len(f.Payload) != 2+checkpointSize {
		return ErrInvalidFrame
	}
	proof := f.Payload[2:]
	stream := p.stream
	stream.NextSequence = binary.BigEndian.Uint64(proof[48:]) + 1
	if stream.NextSequence == 0 || len(p.c.receipts) != 0 {
		return ErrInvalidFrame
	}
	x, y, err := read(stream)
	if err != nil {
		return err
	}
	data := append([]byte{pauseTag, pauseResume}, proof...)
	data = binary.BigEndian.AppendUint32(data, uint32(x))
	data = binary.BigEndian.AppendUint32(data, uint32(y))
	p.c.repair.applied.Store(binary.BigEndian.Uint64(proof[40:]))
	if err = p.c.WriteFrameContext(ctx, Frame{Kind: MessageControl, Payload: data}); err != nil {
		return err
	}
	data[1] = pauseConfirm
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.c.repair.ctx.Done():
		return ErrInvalidFrame
	case echo := <-p.echo:
		if !bytes.Equal(echo, data) {
			return ErrInvalidFrame
		}
	}
	if err = p.finish(); err != nil {
		return err
	}
	select {
	case p.resumed <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-p.c.repair.ctx.Done():
		return ErrInvalidFrame
	}
}

func (p *MotionPause) sendFence(first InputV4Result) error {
	c := p.c
	p.gate.Sending.Lock()
	defer p.gate.Sending.Unlock()
	select {
	case <-c.writeGate:
	case <-c.repair.ctx.Done():
		return ErrInvalidFrame
	case <-time.After(FrameWriteTimeout):
		return context.DeadlineExceeded
	}
	defer func() { c.writeGate <- struct{}{} }()
	s := *c.inputOut
	if s.buttons != 0 || first.Binding != s.reference || first.Event != s.event || first.Entry != s.entry || first.Path != max(1, s.path) {
		return ErrInvalidFrame
	}
	proof := s.checkpoint(max(s.path, 1))
	p.proof <- proof
	if err := c.connection.SetWriteDeadline(time.Now().Add(FrameWriteTimeout)); err != nil {
		return err
	}
	defer c.connection.SetWriteDeadline(time.Time{})
	return c.writer.WriteFrame(Frame{Kind: MessageControl, Payload: append([]byte{pauseTag, pauseFence}, proof...)})
}
