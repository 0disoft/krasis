package application

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMaintenancePauseFencesBothInputDirections(t *testing.T) {
	id, epoch := strings.Repeat("1", 32), strings.Repeat("2", 32)
	rt := newTestRuntime(t, &recordingInputPort{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if !rt.PauseIfLocal(cancel) {
		t.Fatal("did not pause an idle runtime")
	}
	if _, err := rt.BeginOutbound(ctx, id, epoch); !errors.Is(err, context.Canceled) {
		t.Fatal("outbound lease admitted after the pause", err)
	}
	if _, err := rt.PrepareInbound(ctx, id, strings.Repeat("3", 32), epoch); !errors.Is(err, context.Canceled) {
		t.Fatal("inbound lease admitted after the pause", err)
	}
	for _, inbound := range []bool{false, true} {
		busy := newTestRuntime(t, &recordingInputPort{})
		var err error
		if inbound {
			_, err = busy.PrepareInbound(t.Context(), id, strings.Repeat("3", 32), epoch)
		} else {
			_, err = busy.BeginOutbound(t.Context(), id, epoch)
		}
		if err != nil {
			t.Fatal(err)
		}
		if busy.PauseIfLocal(func() { t.Fatal("cancelled a pending lease") }) {
			t.Fatal("the runtime was not idle")
		}
	}
}
