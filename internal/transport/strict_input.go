package transport

import (
	"encoding/binary"

	"github.com/0disoft/krasis/internal/control"
)

const strictHeaderSize = 17

// Strict relative mode retains the native session/epoch envelope. The two
// counters span every lease on this pinned connection in one direction.
type strictCounters struct{ events, positions uint64 }

func (s strictCounters) next(data []byte) (strictCounters, error) {
	_, a, e := DecodeInputPayload(data)
	if e != nil || s.events == ^uint64(0) || s.positions == ^uint64(0) {
		return s, ErrInvalidInputPayload
	}
	if a.Kind == control.InputPointerMove {
		s.positions++
	} else {
		s.events++
	}
	return s, nil
}
func (s *strictCounters) encode(data []byte) ([]byte, error) {
	n, e := s.next(data)
	if e != nil {
		return nil, e
	}
	out := make([]byte, strictHeaderSize+len(data))
	out[0] = 3
	binary.BigEndian.PutUint64(out[1:], n.events)
	binary.BigEndian.PutUint64(out[9:], n.positions)
	copy(out[strictHeaderSize:], data)
	*s = n
	return out, nil
}
func (s *strictCounters) decode(data []byte) ([]byte, error) {
	if len(data) <= strictHeaderSize || data[0] != 3 {
		return nil, ErrInvalidInputPayload
	}
	n, e := s.next(data[strictHeaderSize:])
	if e != nil || binary.BigEndian.Uint64(data[1:]) != n.events || binary.BigEndian.Uint64(data[9:]) != n.positions {
		return nil, ErrInvalidInputPayload
	}
	*s = n
	return data[strictHeaderSize:], nil
}
