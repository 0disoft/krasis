package transport

import (
	"bytes"
	"context"
	"encoding/binary"
	"sync/atomic"
	"time"
)

const addressTag byte = 0xf6
const addressProbeTimeout = 100 * time.Millisecond
const (
	addressOffer byte = iota + 1
	addressAccept
	addressDecline
)

// One speculative TLS connection per reviewed session. Only the primary
// reader may take it, and only before the first generation change.
type motionAddress struct {
	done      chan struct{}
	candidate atomic.Pointer[PeerConnection]
	installed atomic.Bool
	verified  atomic.Bool
}

func (a *motionAddress) discard() {
	if p := a.candidate.Swap(nil); p != nil {
		p.Close()
	}
}

func (a *motionAddress) applied(path uint64) {
	if a != nil && path == 2 && a.installed.Load() {
		a.verified.Store(true)
	}
}

// The two directions share one socket. Freeze BOTH prefixes, even when
// the last active sender has changed since the receipt was queued.
func addressProof(out, in *inputV4Stream) []byte {
	return append(out.checkpoint(2), in.checkpoint(2)...)
}
func addressFrame(phase byte, proof []byte) Frame {
	return Frame{Kind: MessageControl, Payload: append([]byte{addressTag, phase}, proof...)}
}

func (c *PeerConnection) addressIdle() bool {
	r := c.repair
	if r.generation != 1 || c.entry.pending != nil || c.inputIn.buttons != 0 || c.inputOut.buttons != 0 || c.inputIn.position != r.applied.Load() {
		return false
	}
	if c.ranges == nil {
		return c.inputOut.position == 0
	}
	cr := c.ranges.credits
	cr.mu.Lock()
	defer cr.mu.Unlock()
	return cr.size == 0 && c.inputOut.position == cr.confirmed
}

// Called by the primary reader after a verified placement or an offer.
// The old socket stays installed until the primary confirms the exact
// boundary. The candidate carries a proof only, never speculative moves.
func (c *PeerConnection) switchAddress(request []byte) error {
	r := c.repair
	a := r.address
	initiating := request == nil
	if initiating {
		if a.candidate.Load() == nil || len(r.parked) != 0 {
			return nil
		}
		select {
		case <-c.writeGate:
		default:
			return nil
		}
	} else {
		if len(request) != 2+2*checkpointSize || request[1] != addressOffer || c.receipts == nil {
			return ErrInvalidFrame
		}
		select {
		case <-c.writeGate:
		case <-r.ctx.Done():
			return r.ctx.Err()
		case <-time.After(FrameWriteTimeout):
			return context.DeadlineExceeded
		}
	}
	defer func() { c.writeGate <- struct{}{} }()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return r.ctx.Err()
	}
	if initiating && !c.addressIdle() {
		return nil
	}
	if !initiating && a.candidate.Load() == nil {
		select {
		case <-a.done:
		case <-time.After(addressProbeTimeout):
		case <-r.ctx.Done():
			return r.ctx.Err()
		}
	}
	p := a.candidate.Swap(nil)
	installed := false
	defer func() {
		if !installed && p != nil {
			p.Close()
		}
	}()
	deadline := time.Now().Add(FrameWriteTimeout)
	if err := c.connection.SetDeadline(deadline); err != nil {
		return err
	}
	defer c.connection.SetDeadline(time.Time{})
	if initiating {
		if p == nil {
			return context.Canceled
		}
		proof := addressProof(c.inputOut, c.inputIn)
		offer := addressFrame(addressOffer, proof)
		if p.connection.SetWriteDeadline(time.Now().Add(addressProbeTimeout)) != nil || p.writer.WriteFrame(offer) != nil {
			return nil
		}
		if err := c.writer.WriteFrame(offer); err != nil {
			return err
		}
		for {
			f, err := c.reader.ReadFrame()
			if err != nil {
				return err
			}
			if f.Kind == MessageControl && len(f.Payload) == len(offer.Payload) && f.Payload[0] == addressTag {
				// Simultaneous proposals cancel each other without changing either path.
				if f.Payload[1] == addressOffer {
					return nil
				}
				if !bytes.Equal(f.Payload[2:], proof) {
					return ErrInvalidFrame
				}
				if f.Payload[1] == addressDecline {
					return nil
				}
				if f.Payload[1] != addressAccept || hasInput(r.parked) {
					return ErrInvalidFrame
				}
				break
			}
			if len(r.parked) >= motionWindow || len(f.Payload) > 4096 {
				return ErrInvalidFrame
			}
			r.parked = append(r.parked, f)
		}
	} else {
		proof := request[2:]
		decline := func() error { return c.writer.WriteFrame(addressFrame(addressDecline, proof)) }
		if p == nil || !c.addressIdle() || !bytes.Equal(proof, addressProof(c.inputIn, c.inputOut)) {
			return decline()
		}
		if p.connection.SetReadDeadline(time.Now().Add(addressProbeTimeout)) != nil {
			return decline()
		}
		f, err := p.reader.ReadFrame()
		if err != nil || f.Kind != MessageControl || !bytes.Equal(f.Payload, request) {
			return decline()
		}
		if err = c.writer.WriteFrame(addressFrame(addressAccept, proof)); err != nil {
			return err
		}
	}
	old := r.current.Swap(p)
	installed = true
	r.generation = 2
	c.inputIn.path, c.inputOut.path = 2, 2
	a.installed.Store(true)
	old.Close()
	return nil
}

func hasInput(frames []Frame) bool {
	for _, f := range frames {
		if f.Kind == MessageInput {
			return true
		}
	}
	return false
}

func (c *PeerConnection) addressReceipt(f Frame) error {
	if r := c.repair; r != nil && r.address != nil && InputV4Outcome(f.Payload[2]) != InputCancel {
		path := binary.BigEndian.Uint64(f.Payload[27:])
		r.address.applied(path)
		if path == 1 && (c.pause == nil || !c.pause.gate.Paused()) {
			return c.switchAddress(nil)
		}
	}
	return nil
}
