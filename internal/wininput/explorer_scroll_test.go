package wininput

import "testing"

func TestExplorerScrollToggleAndTargetChange(t *testing.T) {
	var s explorerScroll
	if s.middle(0, true) || s.middle(0, false) {
		t.Fatal("ordinary click consumed")
	}
	if !s.middle(10, true) || !s.middle(10, false) {
		t.Fatal("activation")
	}
	for _, pair := range [][2]int32{{12, 0}, {12, -120}, {-48, 240}} {
		if wheel, ok := s.motion(10, pair[0]); !ok || wheel != pair[1] {
			t.Fatal(pair, wheel, ok)
		}
	}
	if !s.middle(10, true) || !s.middle(10, false) || s.window != 0 {
		t.Fatal("second click did not cancel")
	}
	s.middle(10, true)
	if _, ok := s.motion(20, 24); ok || s.window != 0 {
		t.Fatal("scrolled another view")
	}
	if !s.middle(0, false) {
		t.Fatal("orphan button up")
	}
}
