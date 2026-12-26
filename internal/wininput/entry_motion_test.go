package wininput

import (
	"github.com/0disoft/krasis/internal/control"
	"testing"
)

func TestMotionDuringEntry(t *testing.T) {
	sink := &recordingSourceSink{sent: make(chan control.InputAction, 4)}
	s := startSourceSession(t, 8, sink)
	s.Deactivate()
	s.BeginEntryMotion()
	for range 20 {
		if routePhysicalAction(s, nil, control.InputAction{Kind: control.InputPointerMove, DeltaX: 5, DeltaY: -2}, 0) {
			t.Fatal("suppressed local input")
		}
	}
	if e := s.Activate(); e != nil {
		t.Fatal(e)
	}
	if !s.Offer(control.InputAction{Kind: control.InputButtonDown, Code: 1}) {
		t.Fatal("button")
	}
	if got := receiveAction(t, sink.sent); got.Kind != control.InputPointerMove || got.DeltaX != 100 || got.DeltaY != -40 {
		t.Fatal(got)
	}
	if got := receiveAction(t, sink.sent); got.Kind != control.InputButtonDown {
		t.Fatal(got)
	}
	s.Deactivate()
	s.BeginEntryMotion()
	for _, kind := range []control.InputActionKind{control.InputButtonDown, control.InputButtonUp} {
		routePhysicalAction(s, nil, control.InputAction{Kind: kind, Code: 1}, 0)
	}
	if s.Activate() == nil || s.Active() {
		t.Fatal("local click should invalidate crossing")
	}
}
