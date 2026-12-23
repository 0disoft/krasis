//go:build windows

package wininput

import (
	"errors"
	"testing"

	"github.com/0disoft/krasis/internal/application"
)

func TestDirectMotionFencesDragsConfinementAndFailedWrites(t *testing.T) {
	oldClip, oldHeld, oldGet, oldSet := readCursorBounds, lockKeyHeld, callGetCursorPos, callSetCursorPos
	t.Cleanup(func() {
		readCursorBounds, lockKeyHeld, callGetCursorPos, callSetCursorPos = oldClip, oldHeld, oldGet, oldSet
	})
	g := readPlacementGeometry()
	if g.Width < 2 || g.Height < 2 {
		t.Skip("no usable virtual desktop")
	}
	clip := cursorBounds{g.Left, g.Top, g.Left + g.Width, g.Top + g.Height}
	readCursorBounds = func(out *cursorBounds) bool { *out = clip; return true }
	held := true
	lockKeyHeld = func(k uintptr) bool { return held && k == 1 }
	writes := 0
	callGetCursorPos = func(out *point) (uintptr, uintptr, error) {
		*out = point{g.Left + 1, g.Top}
		return 1, 0, nil
	}
	callSetCursorPos = func(args ...uintptr) (uintptr, uintptr, error) {
		writes++
		if int32(args[0]) != g.Left || int32(args[1]) != g.Top+1 {
			t.Fatal("incorrect relative cursor position")
		}
		return 0, 0, errors.New("write failed")
	}
	p := &installedMotionPort{}
	move := func() (bool, error) { return p.directMotion(t.Context(), -20, 1) }
	if used, err := move(); used || err != nil {
		t.Fatal("local drag")
	}
	held = false
	clip.Right--
	if used, err := move(); used || err != nil {
		t.Fatal("confined cursor")
	}
	clip.Right++
	used, err := move()
	var failure *application.InjectionError
	if !used || writes != 1 || !errors.As(err, &failure) || failure.Certainty != application.InjectionOutcomeUnknown {
		t.Fatal("unsafe replay or uncertain result lost", used, writes, err)
	}
}
