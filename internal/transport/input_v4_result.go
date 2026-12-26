package transport

import (
	"bytes"
	"encoding/binary"

	"github.com/0disoft/krasis/internal/control"
)

// InputV4Result reserves a separate control namespace. v4.0 has no
// permission to skip or issue credits. Later negotiated modes can use
// these frames without reinterpreting a successful socket write as OS input.
type InputV4Result struct {
	Binding                         [16]byte
	Entry, Path, Event, First, Last uint64
	Credit                          uint16
	Outcome                         InputV4Outcome
}
type InputV4Outcome byte

const (
	InputApplied  InputV4Outcome = 1
	InputReplaced InputV4Outcome = 2
	InputRejected InputV4Outcome = 3
	InputUnknown  InputV4Outcome = 4
	InputCancel   InputV4Outcome = 5
	InputReleased InputV4Outcome = 6
)
const resultV4Size = 3 + 16 + 5*8 + 2

func (r InputV4Result) valid() bool {
	if r.Binding == [16]byte{} || r.Entry == 0 || r.Path == 0 || r.Credit > control.MaxPathMoves || r.First > r.Last || r.Last-r.First >= control.MaxPathMoves {
		return false
	}
	if r.First == 0 && r.Last != 0 {
		return false
	}
	switch r.Outcome {
	case InputReplaced:
		return r.First != 0
	case InputApplied:
		return r.Event != 0 || r.First != 0
	case InputRejected, InputUnknown, InputCancel, InputReleased:
		return r.Credit == 0
	default:
		return false
	}
}
func (r InputV4Result) Frame() (Frame, error) {
	if !r.valid() {
		return Frame{}, ErrInvalidFrame
	}
	b := make([]byte, resultV4Size)
	b[0], b[1], b[2] = 0xf4, 4, byte(r.Outcome)
	copy(b[3:], r.Binding[:])
	for i, v := range [...]uint64{r.Entry, r.Path, r.Event, r.First, r.Last} {
		binary.BigEndian.PutUint64(b[19+i*8:], v)
	}
	binary.BigEndian.PutUint16(b[resultV4Size-2:], r.Credit)
	return Frame{Kind: MessageControl, Payload: b}, nil
}

// Require an exact outstanding request. No result can cross an entry,
// movement path or an event barrier. Unknown never means retry a button.
func (r InputV4Result) Check(f Frame) error {
	want, err := r.Frame()
	if err != nil || f.Kind != want.Kind || len(f.Payload) != resultV4Size || !bytes.Equal(f.Payload, want.Payload) {
		return ErrInvalidFrame
	}
	return nil
}
