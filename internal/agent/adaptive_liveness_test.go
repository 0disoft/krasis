package agent

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

func TestLinkTrendNeedsIndependentSilentSamples(t *testing.T) {
	p := LivenessPolicy{HeartbeatInterval: 250 * time.Millisecond, PeerTimeout: 2 * time.Second}
	start := time.Now()
	w := application.LeaseWatch{State: control.StateInboundActive, SessionID: "first", Progress: start}
	var trend linkTrend
	for _, tc := range []struct {
		gap, late time.Duration
		want      linkPhase
		retire    bool
	}{
		{250, 0, linkNormal, false}, {500, 0, linkDelayed, false}, {750, 0, linkConfirming, false},
		{1500, 750, linkDelayed, false}, {1750, 0, linkConfirming, false}, {1875, 0, linkConfirming, true}, {2000, 0, linkExpired, false},
	} {
		if retire := trend.sample(w, start.Add(tc.gap*time.Millisecond), tc.late*time.Millisecond, p); retire != tc.retire || trend.phase != tc.want {
			t.Fatal(tc, trend)
		}
	}
	w.SessionID = "second"
	if trend.sample(w, start.Add(1750*time.Millisecond), 0, p) {
		t.Fatal("inherited a previous session")
	}
	w.Progress = start.Add(1800 * time.Millisecond)
	if trend.sample(w, w.Progress, 0, p) || trend.phase != linkDelayed {
		t.Fatal("did not track recovered delay")
	}
	for range 4 {
		w.Progress = w.Progress.Add(p.HeartbeatInterval)
		trend.sample(w, w.Progress, 0, p)
	}
	if trend.phase != linkNormal {
		t.Fatal("healthy run did not reset")
	}
}

type stalledPulsePipe struct {
	checkingPipe
	stalled, replied bool
}

func (c *stalledPulsePipe) WriteFrameContext(ctx context.Context, f transport.Frame) error {
	if f.Kind == transport.MessageHeartbeat {
		if !c.stalled {
			c.stalled = true
			time.Sleep(1800 * time.Millisecond)
		}
		if f.Payload[2] == 2 {
			c.replied = true
		}
	}
	return c.framedConnection.WriteFrameContext(ctx, f)
}

func TestJoinedAgentsRecoverAfterBlockedPulse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		left, right := openConnectionPair(t)
		source := &stalledPulsePipe{checkingPipe: checkingPipe{left}}
		hook := &triggerHook{returned: make(chan struct{})}
		input := newTestInput(false)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		cfg := DefaultConfig(control.BoundaryConfig{Edge: control.ScreenEdgeRight, ScreenWidth: 100, RearmDistance: 10})
		cfg.Liveness = &LivenessPolicy{HeartbeatInterval: 250 * time.Millisecond, PeerTimeout: 2 * time.Second}
		done := make(chan error, 2)
		for _, d := range []Dependencies{
			{Connection: source, Hook: hook, Input: newTestInput(false), Effects: noopEffects{}, Authorizer: acceptingAuthorizer{}},
			{Connection: checkingPipe{right}, Hook: &idleHook{}, Input: input, Effects: noopEffects{}, Authorizer: acceptingAuthorizer{}},
		} {
			go func() { _, err := RunSession(ctx, cfg, d); done <- err }()
		}
		defer func() { cancel(); <-done; <-done }()
		select {
		case <-input.moves:
		case <-ctx.Done():
			t.Fatal("missing input")
		}
		time.Sleep(2600 * time.Millisecond)
		synctest.Wait()
		if len(done) != 0 || !source.replied {
			t.Fatal("session stopped or reply missing", len(done), source.replied)
		}
		select {
		case <-hook.returned:
		default:
			t.Fatal("source still capturing")
		}
	})
}
