package transport

import (
	"bytes"
	"encoding/binary"
)

// The motion writer knows the extent of a replacement only when it drains
// its queue. The control writer can already be waiting for the click reply.
type motionExtent struct {
	entry, first, last uint64
}

func extentOf(data []byte) motionExtent {
	return motionExtent{
		entry: binary.BigEndian.Uint64(data[17:]),
		first: binary.BigEndian.Uint64(data[57:]),
		last:  binary.BigEndian.Uint64(data[41:]),
	}
}

// Attest the last covered position, never the application of the button.
// Event identifies the prospective press. The echo also binds the button,
// exact sequence and the required position when this entry has no moves.
func (m motionExtent) receipt(click []byte) (Frame, error) {
	if len(click) < inputV4Header || click[0] != 4 {
		return Frame{}, ErrInvalidFrame
	}
	r := InputV4Result{
		Entry:   binary.BigEndian.Uint64(click[17:]),
		Path:    binary.BigEndian.Uint64(click[25:]),
		Event:   binary.BigEndian.Uint64(click[33:]),
		Outcome: InputApplied,
	}
	copy(r.Binding[:], click[1:17])
	required := binary.BigEndian.Uint64(click[65:])
	if r.Event == 0 || required != binary.BigEndian.Uint64(click[41:]) || required != m.last || m.entry > r.Entry {
		return Frame{}, ErrInvalidFrame
	}
	if m.entry == r.Entry {
		if m.first == 0 || m.first > m.last || m.last-m.first >= motionWindow {
			return Frame{}, ErrInvalidFrame
		}
		r.First, r.Last = m.first, m.last
		if m.first < m.last {
			r.Outcome = InputReplaced
		}
	}
	return r.Frame()
}

// Called under the confirmation mutex. An acknowledgement from a previous
// round trip or a different coverage interval must not unlock the writer.
func (s *entryConfirmation) matchesReply(data []byte) bool {
	if !s.every {
		return bytes.Equal(data, s.expected)
	}
	if len(s.expected) < 2+inputV4Header || len(data) != len(s.expected)+resultV4Size || !bytes.Equal(data[:len(s.expected)], s.expected) {
		return false
	}
	proof, err := s.sentRange.receipt(s.expected[2:])
	return err == nil && bytes.Equal(data[len(s.expected):], proof.Payload)
}
