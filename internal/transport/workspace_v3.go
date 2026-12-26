package transport

import (
	"bytes"
	"encoding/json"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

type Agreement struct {
	InputBase                           string `json:",omitempty"`
	Command                             v2.Command
	Intent, Phase, Pair, Digest, Source string
	Relative                            bool
}

// AgreeV3 demands byte-identical decisions. No peer-selected defaults.
func (c WorkspaceChannel) AgreeV3(a Agreement, first bool) error {
	return c.AgreeInput(a, first, false)
}
func (c WorkspaceChannel) AgreeInput(a Agreement, first, v4 bool) error {
	version := uint8(3)
	if v4 {
		version = 4
	}
	if c.Reader == nil || c.Writer == nil || c.Reader.version != version || c.Writer.version != version || c.Peer.Validate() != nil || !a.Command.Valid() || !v1.ValidHex(a.Digest, 64) || !v1.ValidHex(a.Pair, 32) {
		return ErrInvalidFrame
	}
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	send := func() error { return c.Writer.WriteFrame(Frame{Kind: MessageControl, Payload: data}) }
	if first {
		if err = send(); err != nil {
			return err
		}
	}
	f, err := c.Reader.ReadFrame()
	if err != nil {
		return err
	}
	if f.Kind != MessageControl || !bytes.Equal(f.Payload, data) {
		return ErrInvalidFrame
	}
	if !first {
		return send()
	}
	return nil
}

type Target struct{ X, Y uint16 }

func (t Target) Pixels(r control.MonitorRect) (int32, int32) {
	scale := func(n uint16, size int32) int32 { return int32((int64(n)*int64(size-1) + 32767) / 65535) }
	return r.Left + scale(t.X, r.Width), r.Top + scale(t.Y, r.Height)
}

type Sample struct {
	Action control.InputAction
	Target *Target
}
type InputV3 struct {
	Binding                   [16]byte
	Display, Epoch            string
	Revision, Event, Position uint64
	Relative                  bool
	Sample
}
type CursorStream struct {
	binding         v1.Binding
	display         string
	relative        bool
	event, position uint64
	last            Target
	buttons         map[uint32]bool
}

func NewCursorStream(b v1.Binding, display string, relative bool) *CursorStream {
	return &CursorStream{binding: b, display: display, relative: relative, buttons: map[uint32]bool{}}
}

// Both counters are contiguous in 1.0. A click repeats its exact anchor.
// A held button forces strict movement even in a positioned stream.
func (s *CursorStream) next(x Sample) (InputV3, error) {
	b := s.binding
	a := x.Action
	move := a.Kind == control.InputPointerMove
	button := a.Kind == control.InputButtonDown || a.Kind == control.InputButtonUp
	if !b.Valid() || !v1.ValidHex(s.display, 32) || s.position == ^uint64(0) || s.event == ^uint64(0) {
		return InputV3{}, ErrInvalidFrame
	}
	if move && !s.relative {
		if a.Code != 0 || a.DeltaX != 0 || a.DeltaY != 0 {
			return InputV3{}, ErrInvalidFrame
		}
	} else if a.Validate() != nil {
		return InputV3{}, ErrInvalidFrame
	}
	if (x.Target != nil) != (!s.relative && (move || button)) {
		return InputV3{}, ErrInvalidFrame
	}
	if button && (!s.relative && (s.position == 0 || *x.Target != s.last) || s.buttons[a.Code] == (a.Kind == control.InputButtonDown)) {
		return InputV3{}, ErrInvalidFrame
	}
	p := InputV3{Binding: b.Reference(), Epoch: b.Epoch, Revision: b.Revision, Display: s.display, Relative: s.relative, Position: s.position, Event: s.event, Sample: x}
	if move {
		p.Position++
	} else {
		p.Event++
	}
	return p, nil
}
func (s *CursorStream) advance(p InputV3) {
	s.position, s.event = p.Position, p.Event
	if p.Target != nil {
		s.last = *p.Target
	}
	switch p.Action.Kind {
	case control.InputButtonDown:
		s.buttons[p.Action.Code] = true
	case control.InputButtonUp:
		delete(s.buttons, p.Action.Code)
	}
}
func (s *CursorStream) Encode(x Sample) (Frame, InputV3, error) {
	p, e := s.next(x)
	if e != nil {
		return Frame{}, p, e
	}
	data, e := json.Marshal(p)
	if e != nil {
		return Frame{}, p, e
	}
	s.advance(p)
	return Frame{Kind: MessageInput, Payload: data}, p, nil
}
func (s *CursorStream) Decode(f Frame) (InputV3, error) {
	var p InputV3
	if f.Kind != MessageInput || len(f.Payload) > 1024 || json.Unmarshal(f.Payload, &p) != nil {
		return InputV3{}, ErrInvalidFrame
	}
	want, e := s.next(p.Sample)
	if e != nil {
		return InputV3{}, e
	}
	data, e := json.Marshal(want)
	if e != nil || !bytes.Equal(f.Payload, data) {
		return InputV3{}, ErrInvalidFrame
	}
	s.advance(p)
	return p, nil
}

// Receipt does not echo coordinates or key codes.
func (p InputV3) Receipt(applied, verified bool) Frame {
	data, _ := json.Marshal(struct {
		Binding                     [16]byte
		Event, Position             uint64
		Received, Applied, Verified bool
	}{p.Binding, p.Event, p.Position, true, applied, verified})
	return Frame{Kind: MessageControl, Payload: data}
}
func (p InputV3) CheckReceipt(f Frame) error {
	if f.Kind != MessageControl || !bytes.Equal(f.Payload, p.Receipt(true, p.Target != nil).Payload) {
		return ErrInvalidFrame
	}
	return nil
}
