package transport

import (
	"bytes"
	"context"
	"encoding/binary"

	"github.com/0disoft/krasis/internal/control"
)

// The reader creates this ordered barrier only after checking the old
// stream's final header. It is never a valid wire kind.
const MessageMotionEnd MessageKind = 246
const endTag byte = 0xf8
const endRequest byte = 0x81
const endReleased byte = 0x82

type motionEnd struct {
	armed chan ControlCommand
	ack   chan []byte
	flush func(context.Context) error
}

func (p *MotionPause) ArmReturn(cmd ControlCommand) error {
	if p == nil || p.end == nil || cmd.Height == 0 {
		return nil
	}
	if p.gate.Paused() {
		return ErrInvalidFrame
	}
	select {
	case p.end.armed <- cmd:
		return nil
	default:
		return ErrInvalidFrame
	}
}

// A crossing without any input still needs a unique session reference.
// Construct that header on a copy, without consuming an entry or sequence.
func (s inputV4Stream) finalHeader(cmd ControlCommand) ([]byte, error) {
	if cmd.Kind != ControlLeaseRevoke || !cmd.Height.Valid() || cmd.Height == 0 || s.buttons != 0 {
		return nil, ErrInvalidFrame
	}
	if s.session != cmd.SessionID || s.epoch != cmd.Epoch {
		ref, err := s.sessionReference(cmd.SessionID, cmd.Epoch)
		if err != nil || s.entry == ^uint64(0) {
			return nil, ErrInvalidFrame
		}
		s.reference, s.entry, s.sequence = ref, s.entry+1, 0
	}
	raw, err := EncodeControlPayload(cmd)
	if err != nil {
		return nil, err
	}
	return append(s.checkpoint(max(1, s.path)), raw...), nil
}
func (m motionExtent) endBytes(proof []byte) []byte {
	if m.entry != binary.BigEndian.Uint64(proof[16:]) {
		return make([]byte, 24)
	}
	b := binary.BigEndian.AppendUint64(nil, m.entry)
	b = binary.BigEndian.AppendUint64(b, m.first)
	return binary.BigEndian.AppendUint64(b, m.last)
}

// Called under the semantic writer permit, before returning the physical
// pointer. The independent primary reader continues accepting credits.
func (p *MotionPause) FinishReturn(parent context.Context, cmd ControlCommand, stream control.OutboundStream) error {
	if p == nil || p.end == nil || cmd.Height == 0 {
		return nil
	}
	if p.gate.Paused() {
		return ErrInvalidFrame
	}
	ctx, cancel := context.WithTimeout(parent, FrameWriteTimeout)
	defer cancel()
	c := p.c
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.writeGate:
	}
	proof, err := c.inputOut.finalHeader(cmd)
	c.writeGate <- struct{}{}
	if err != nil || stream.SessionID != cmd.SessionID || stream.Epoch != cmd.Epoch || stream.NextSequence == 0 || binary.BigEndian.Uint64(proof[48:]) != stream.NextSequence-1 {
		return ErrInvalidFrame
	}
	if err = c.WriteFrameContext(ctx, Frame{Kind: MessageControl, Payload: append([]byte{endTag, endRequest}, proof...)}); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.repair.ctx.Done():
		return ErrInvalidFrame
	case receipt := <-p.end.ack:
		cr := c.ranges.credits
		cr.mu.Lock()
		drained := cr.size == 0
		cr.mu.Unlock()
		c.entry.mu.Lock()
		last := c.entry.sentRange
		c.entry.mu.Unlock()
		if !drained || !bytes.Equal(receipt, append(proof, last.endBytes(proof)...)) {
			return ErrInvalidFrame
		}
		return nil
	}
}

func (p *MotionPause) readEnd(data []byte) (Frame, error) {
	if p.end == nil || p.gate.Paused() || len(data) < 2+checkpointSize {
		return Frame{}, ErrInvalidFrame
	}
	switch data[1] {
	case endRequest:
		select {
		case cmd := <-p.end.armed:
			proof, err := p.c.inputIn.finalHeader(cmd)
			if err != nil || !bytes.Equal(data[2:], proof) || p.c.entry.pending != nil {
				return Frame{}, ErrInvalidFrame
			}
			return Frame{Kind: MessageMotionEnd, Payload: append(proof, p.c.entry.receivedRange.endBytes(proof)...)}, nil
		default:
			return Frame{}, ErrInvalidFrame
		}
	case endReleased:
		select {
		case p.end.ack <- data[2:]:
			return Frame{}, nil
		default:
			return Frame{}, ErrInvalidFrame
		}
	}
	return Frame{}, ErrInvalidFrame
}

func (p *MotionPause) ConfirmReturn(parent context.Context, f Frame, retired func(control.InputStream) bool) error {
	if p == nil || p.end == nil || len(f.Payload) <= checkpointSize+24 {
		return ErrInvalidFrame
	}
	cmd, err := DecodeControlPayload(f.Payload[checkpointSize : len(f.Payload)-24])
	seq := binary.BigEndian.Uint64(f.Payload[48:])
	if err != nil || seq == ^uint64(0) || !retired(control.InputStream{SessionID: cmd.SessionID, Epoch: cmd.Epoch, NextSequence: seq + 1}) {
		return ErrInvalidFrame
	}
	ctx, cancel := context.WithTimeout(parent, FrameWriteTimeout)
	defer cancel()
	if err = p.end.flush(ctx); err != nil {
		return err
	}
	return p.c.WriteFrameContext(ctx, Frame{Kind: MessageControl, Payload: append([]byte{endTag, endReleased}, f.Payload...)})
}
