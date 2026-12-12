package residentagent

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/agentlifecycle"
	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/wininput"
)

func TestDisplayWatchRetiresPreviewOnDPIChangeAndCannotRearmOldGeometry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		expected := wininput.DisplayGeometry{Count: 2, Left: -1280, Width: 1280, Height: 800,
			Monitors: [2]control.MonitorRect{{Left: -1280, Width: 1280, Height: 800}, {Width: 1920, Height: 1080}}, DPI: [2]uint32{120, 96}}
		if slot, dpi := expected.SelectedPosition(); slot != "LEFT" || dpi != 120 {
			t.Fatal(slot, dpi)
		}
		var layout atomic.Pointer[wininput.DisplayGeometry]
		layout.Store(&expected)
		retired := make(chan struct{})
		check := displayGeometryGuard(t.Context(), expected, func() wininput.DisplayGeometry { return *layout.Load() }, func() { close(retired) })
		stop := startDisplayGeometryWatch(t.Context(), check)
		defer stop()
		synctest.Wait()
		select {
		case <-retired:
			t.Fatal("stable geometry was retired")
		default:
		}
		changed := expected
		changed.DPI[0] = 144
		layout.Store(&changed)
		time.Sleep(250 * time.Millisecond)
		synctest.Wait()
		select {
		case <-retired:
		default:
			t.Fatal("scale-only change left old boundaries active")
		}
		layout.Store(&expected)
		if !errors.Is(check(), wininput.ErrDisplayGeometryChanged) {
			t.Fatal("original native geometry rearmed a retired session")
		}
		if err := displayGeometryGuard(t.Context(), expected, func() wininput.DisplayGeometry { return *layout.Load() }, func() { t.Error("new matching geometry retired") })(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestPreviewDisplayTransitionRequiresNativeOwnerProof(t *testing.T) {
	if !wininput.DualMonitorPreview {
		t.Skip("development preview is disabled")
	}
	bounded, release := context.WithTimeout(t.Context(), 2*time.Second)
	defer release()
	ctx, stop := context.WithCancelCause(bounded)
	defer stop(nil)
	cause := &agentlifecycle.TransitionError{Event: agentlifecycle.EventDisplayChange}
	if displayChangeOnly(cause) {
		t.Fatal("display notification alone proved input retirement")
	}
	_, proof := agent.RunSession(ctx, agent.DefaultConfig(control.BoundaryConfig{
		Edge: control.ScreenEdgeRight, ScreenWidth: 100, RearmDistance: 10,
	}), agent.Dependencies{
		Connection: lifecycleCanceledPeer{stop: stop, cause: cause}, Hook: lifecycleIdleHook{},
		Input: wininput.NewInputAdapter(), Effects: agent.RuntimeEffects{}, Authorizer: agent.AuthenticatedPeerAuthorizer{},
	})
	if !displayChangeOnly(errors.Join(context.Canceled, proof)) {
		t.Fatal("verified display transition did not reach the reconnect path", proof)
	}
	if displayChangeOnly(errors.Join(proof, application.TokenReleaseError{Err: context.Canceled})) {
		t.Fatal("a failed pressed input release permitted automatic reconnect")
	}
}
