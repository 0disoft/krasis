package transport

import (
	"bytes"
	"encoding/binary"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

// v4.0 only accepts a one-step path. The original payload contains its
// signed dx/dy, session, epoch and exact sequence. The binding also fixes
// the destination display through the reviewed route and topology revision.
const inputV4Header = 1 + 16 + 7*8

type inputV4Stream struct {
	binding                          v1.Binding
	reference                        [16]byte
	session, epoch                   string
	sequence, entry, event, position uint64
	buttons                          uint8
	path                             uint64
}

func newInputV4Stream(d v1.Document, c v2.Command, src, dst string) (*inputV4Stream, error) {
	route := v1.SeedID("route", d.Active+src)
	r := d.Spaces[d.Active].Routes[route]
	if !c.Valid() || d.Revision != c.Revision || !d.Live(src) || !d.Live(dst) || d.Displays[r.From.Display].Device != src || d.Displays[r.To.Display].Device != dst {
		return nil, ErrInvalidFrame
	}
	for _, g := range d.Spaces[d.Active].Grants {
		if g.Source == src && g.Target == dst && g.Input && g.Revision > 0 && g.Revision <= c.Revision {
			return &inputV4Stream{binding: v1.Binding{Workspace: d.Active, Revision: c.Revision, Term: c.Expected + 1, Source: src, Target: dst, Route: route, Grant: g.Revision, Lease: c.ID}}, nil
		}
	}
	return nil, ErrPeerAuthentication
}

// Both directions independently reconstruct the canonical header. A frame
// rejected here never advances counters, including the held-button mask.
func (s inputV4Stream) next(data []byte, header []byte) (inputV4Stream, error) {
	e, a, err := DecodeInputPayloadReusingIdentifiers(data, control.InputEnvelope{SessionID: s.session, Epoch: s.epoch})
	if err != nil || s.event == ^uint64(0) || s.position == ^uint64(0) {
		return s, ErrInvalidInputPayload
	}
	if e.SessionID != s.session || e.Epoch != s.epoch {
		if e.Sequence != 1 || s.entry == ^uint64(0) {
			return s, ErrInvalidInputPayload
		}
		s.entry++
		s.session, s.epoch = e.SessionID, e.Epoch
		s.sequence, s.buttons = 0, 0
		ref, err := s.sessionReference(e.SessionID, e.Epoch)
		if err != nil {
			return s, err
		}
		s.reference = ref
	}
	if s.sequence == ^uint64(0) || e.Sequence != s.sequence+1 {
		return s, ErrInvalidInputPayload
	}
	s.sequence = e.Sequence
	base := s.position
	var first uint64
	if a.Kind == control.InputPointerMove && s.buttons == 0 {
		s.position++
		first = s.position
	} else {
		s.event++
		switch a.Kind {
		case control.InputButtonDown:
			s.buttons |= 1 << (a.Code - 1)
		case control.InputButtonUp:
			s.buttons &^= 1 << (a.Code - 1)
		}
	}
	header[0] = 4
	copy(header[1:], s.reference[:])
	// Entry, path generation, reliable event, final position, path base,
	// first covered position (zero for events), required position.
	for i, n := range [...]uint64{s.entry, max(s.path, 1), s.event, s.position, base, first, base} {
		binary.BigEndian.PutUint64(header[17+8*i:], n)
	}
	return s, nil
}
func (s *inputV4Stream) encode(data []byte) ([]byte, error) {
	out := make([]byte, inputV4Header+len(data))
	next, e := s.next(data, out[:inputV4Header])
	if e != nil {
		return nil, e
	}
	copy(out[inputV4Header:], data)
	*s = next
	return out, nil
}
func (s *inputV4Stream) decode(data []byte) ([]byte, error) {
	if len(data) <= inputV4Header {
		return nil, ErrInvalidInputPayload
	}
	var h [inputV4Header]byte
	next, e := s.next(data[inputV4Header:], h[:])
	if e != nil || !bytes.Equal(data[:inputV4Header], h[:]) {
		return nil, ErrInvalidInputPayload
	}
	*s = next
	return data[inputV4Header:], nil
}

func (s inputV4Stream) sessionReference(session, epoch string) ([16]byte, error) {
	b := s.binding
	b.Session = v1.SeedID("native-session", session)
	b.Epoch = v1.SeedID("native-epoch", epoch)
	if !b.Valid() {
		return [16]byte{}, ErrInvalidInputPayload
	}
	return b.Reference(), nil
}
