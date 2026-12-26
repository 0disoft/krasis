package transport

import (
	"bytes"
	"context"
	"sync"

	"github.com/0disoft/krasis/internal/control"
)

// MessageEntryProbe is a local dispatch tag, never a valid wire frame kind.
// Probes are ordered behind all preceding moves by the normal input queue.
const MessageEntryProbe MessageKind = 250
const entryMarker byte = 0xfa
const entryRequest byte = 0xf1
const entryVerified byte = 0xf2

// Only the authenticated reader creates this local tag. It attaches the
// coverage receipt before the ordered dispatcher checks the actual cursor.
const clickRequest byte = 0xf3

func IsClickProbe(f Frame) bool {
	return f.Kind == MessageEntryProbe && len(f.Payload) >= 2 && f.Payload[0] == entryMarker && f.Payload[1] == clickRequest
}

type entryEpoch struct{ session, epoch string }
type entryConfirmation struct {
	every         bool
	sentRange     motionExtent // protected by mu
	receivedRange motionExtent // reader only
	sendOnly      bool
	v4            *inputV4Stream
	// Each direction has one owner (wire reader or serialized writer).
	sent, received entryEpoch
	pending        []byte
	mu             sync.Mutex
	expected       []byte
	ready          chan struct{}
	closed         chan struct{}
}

func clickOffset(data []byte) int {
	if len(data) > 0 && data[0] == 4 {
		return inputV4Header
	}
	return strictHeaderSize
}
func clickEpoch(data []byte) (entryEpoch, bool) {
	offset := clickOffset(data)
	if len(data) < offset+inputPayloadHeaderSize || data[offset+1] != encodeInputActionKind(control.InputButtonDown) {
		return entryEpoch{}, false
	}
	env, a, e := DecodeInputPayload(data[offset:])
	return entryEpoch{env.SessionID, env.Epoch}, e == nil && a.Kind == control.InputButtonDown
}
func EntryProbe(f Frame) (control.InputEnvelope, Frame, error) {
	if f.Kind != MessageEntryProbe || len(f.Payload) < 2+strictHeaderSize+inputPayloadHeaderSize || f.Payload[0] != entryMarker || (f.Payload[1] != entryRequest && !IsClickProbe(f)) {
		return control.InputEnvelope{}, Frame{}, ErrInvalidFrame
	}
	offset := 2 + clickOffset(f.Payload[2:])
	end := len(f.Payload)
	if IsClickProbe(f) {
		end -= resultV4Size
	}
	if end < offset {
		return control.InputEnvelope{}, Frame{}, ErrInvalidFrame
	}
	env, a, e := DecodeInputPayload(f.Payload[offset:end])
	if e != nil || a.Kind != control.InputButtonDown {
		return control.InputEnvelope{}, Frame{}, ErrInvalidFrame
	}
	data := bytes.Clone(f.Payload)
	data[1] = entryVerified
	return env, Frame{Kind: MessageControl, Payload: data}, nil
}

// The ACK binds the exact prospective click (including both strict counters,
// session, epoch and sequence) to this authenticated connection. No cursor
// coordinates leave the receiver. An interrupted probe is never replayed.
func (s *entryConfirmation) beforeClick(ctx context.Context, data []byte, write func(Frame) error) error {
	epoch, down := clickEpoch(data)
	if !down || !s.every && s.sent == epoch {
		return nil
	}
	probe := Frame{Kind: MessageControl, Payload: append([]byte{entryMarker, entryRequest}, data...)}
	ready := make(chan struct{})
	s.mu.Lock()
	s.expected = append([]byte{entryMarker, entryVerified}, data...)
	s.ready = ready
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.ready = nil; s.expected = nil; s.mu.Unlock() }()
	if e := write(probe); e != nil {
		return e
	}
	select {
	case <-ready:
		select {
		case <-s.closed:
			return ErrInvalidFrame
		default:
		}
		s.sent = epoch
		return ctx.Err()
	case <-s.closed:
		return ErrInvalidFrame
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *entryConfirmation) receive(f *Frame, counters strictCounters) (bool, error) {
	if f.Kind == MessageInput {
		if s.sendOnly {
			return false, nil
		}
		epoch, down := clickEpoch(f.Payload)
		needsProof := down && (s.every || epoch != s.received)
		if needsProof || s.pending != nil {
			if !needsProof || !bytes.Equal(s.pending, f.Payload) {
				return false, ErrInvalidFrame
			}
			s.received = epoch
			s.pending = nil
		}
		return false, nil
	}
	if f.Kind != MessageControl || len(f.Payload) < 2 || f.Payload[0] != entryMarker {
		return false, nil
	}
	switch f.Payload[1] {
	case entryVerified:
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.ready == nil || !s.matchesReply(f.Payload) {
			return false, ErrInvalidFrame
		}
		close(s.ready)
		s.ready = nil
		return true, nil
	case entryRequest:
		if s.sendOnly {
			return false, ErrInvalidFrame
		}
		data := f.Payload[2:]
		var e error
		if s.v4 != nil {
			copy := *s.v4
			_, e = copy.decode(data)
		} else {
			_, e = counters.decode(data)
		}
		if e != nil {
			return false, e
		}
		epoch, ok := clickEpoch(data)
		if !ok || !s.every && epoch == s.received || s.pending != nil {
			return false, ErrInvalidFrame
		}
		if s.every {
			proof, err := s.receivedRange.receipt(data)
			if err != nil {
				return false, err
			}
			f.Payload = append(f.Payload, proof.Payload...)
			f.Payload[1] = clickRequest
		}
		s.pending = bytes.Clone(data)
		f.Kind = MessageEntryProbe
		return false, nil
	default:
		return false, ErrInvalidFrame
	}
}
