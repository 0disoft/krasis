package inputworker

import (
	"context"
	"testing"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
)

type motionProbe struct {
	recordingInput
	ordinary, unpressed, reads int
}

func (p *motionProbe) Move(context.Context, int32, int32) error          { p.ordinary++; return nil }
func (p *motionProbe) MoveUnpressed(context.Context, int32, int32) error { p.unpressed++; return nil }
func (p *motionProbe) CursorPosition(context.Context) (int32, int32, error) {
	p.reads++
	return -10, 20, nil
}
func (*motionProbe) SetCursorPosition(context.Context, int32, int32) error {
	panic("unexpected cursor set")
}

func TestUnpressedMoveKeepsReadbackAndDragOrder(t *testing.T) {
	p := &motionProbe{}
	var held control.PressedState
	run := func(cmd request) {
		t.Helper()
		var ack response
		if err := applyCommand(t.Context(), p, &held, cmd, &ack); err != nil {
			t.Fatal(err)
		}
		if cmd.op == opMoveRead && (ack.x != -10 || ack.y != 20) {
			t.Fatal("lost cursor readback")
		}
	}
	move := request{op: opMoveRead, x: 4}
	run(move)
	for _, token := range []control.PressedToken{{Kind: control.PressedMouseButton, Code: 1}, {Kind: control.PressedKeyboardKey, Code: 30}} {
		run(request{op: opPress, token: token})
		run(move)
		run(request{op: opRelease, token: token})
		run(move)
	}
	run(request{op: opMove, x: 1})
	if p.ordinary != 3 || p.unpressed != 3 || p.reads != 5 {
		t.Fatal(p.ordinary, p.unpressed, p.reads)
	}
}

type entryMotionProbe struct {
	cursorInput
	placement application.CursorPlacement
	entries   int
}

func (p *entryMotionProbe) CursorEntryVerified() { p.entries++ }
func (p *entryMotionProbe) PlaceCursor(context.Context, int32, int32) (application.CursorPlacement, error) {
	return p.placement, nil
}

func TestEntryMotionRequiresExactVerifiedPlacement(t *testing.T) {
	for _, op := range []operation{opCursorEntry, opCursorEntryProbe} {
		p := &entryMotionProbe{}
		for _, x := range [][2]int32{{10, 11}, {11, 11}, {11, 10}, {10, 10}} {
			p.placement = application.CursorPlacement{TargetX: x[0], X: x[1], TargetY: -1, Y: -1}
			var ack response
			if err := enterCursorResponse(t.Context(), p, &control.PressedState{}, request{op: op, x: 10, y: -1}, &ack); err != nil {
				t.Fatal(err)
			}
			if (p.entries == 1) != (x[0] == 10 && x[1] == 10) {
				t.Fatal(op, x, p.entries)
			}
		}
	}
}
