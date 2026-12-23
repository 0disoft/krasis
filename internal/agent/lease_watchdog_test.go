package agent

import (
	"context"
	"errors"
	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peer"
	"testing"
	"testing/synctest"
	"time"
)

type watchdogInput struct {
	*testInput
	pressed int
}

func (input *watchdogInput) Press(context.Context, control.PressedToken) error {
	input.pressed++
	return nil
}
func (input *watchdogInput) Release(context.Context, control.PressedToken) error {
	input.pressed--
	return nil
}

func TestWatchdogInterruptsBlockedGateWithoutExternalCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		input := &watchdogInput{testInput: newTestInput(false)}
		runtime, _ := application.NewSessionRuntime(noopEffects{}, input)
		_, err := runtime.GrantInbound(context.Background(), control.Event{Kind: control.EventInboundLeaseGranted, SessionID: "s", LeaseID: "l"}, "e", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := runtime.HandleInputAction(context.Background(), control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: 1}, control.InputAction{Kind: control.InputButtonDown, Code: 1}); err != nil {
			t.Fatal(err)
		}
		coordinator, _ := peer.NewSessionWriteCoordinator(&livenessWriter{})
		closed := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			coordinator.Execute(context.Background(), func(peer.FrameWriter) error { <-closed; return nil })
			coordinator.Execute(context.Background(), func(peer.FrameWriter) error { return runtime.Fail(context.Background(), peer.ErrPeerLivenessExpired) })
		}()
		synctest.Wait()
		err = runLeaseWatchdog(context.Background(), runtime.LeaseWatch, LivenessPolicy{HeartbeatInterval: time.Second, PeerTimeout: 2 * time.Second}, func(error) { close(closed) })
		<-done
		if !errors.Is(err, peer.ErrPeerLivenessExpired) || input.pressed != 0 || runtime.Snapshot().PressedCount != 0 {
			t.Fatalf("watchdog=%v pressed=%d", err, input.pressed)
		}
	})
}

func TestWatchdogBoundsPendingHandshake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		watch := application.LeaseWatch{State: control.StatePending, Progress: time.Now()}
		stopped := false
		err := runLeaseWatchdog(context.Background(), func() application.LeaseWatch { return watch }, LivenessPolicy{HeartbeatInterval: time.Second, PeerTimeout: 2 * time.Second}, func(error) { stopped = true })
		if !stopped || !errors.Is(err, ErrLeaseHandshakeExpired) || time.Since(watch.Progress) != 5*time.Second {
			t.Fatalf("pending watchdog=%v", err)
		}
	})
}

func TestWatchdogUsesExecutionTimeAfterDelayedTick(t *testing.T) {
	start := time.Unix(100, 0)
	ticks := make(chan time.Time, 1)
	ticks <- start.Add(250 * time.Millisecond)
	watch := application.LeaseWatch{State: control.StateInboundActive, Progress: start}
	stopped := false
	err := runLeaseWatchdogTicks(context.Background(), func() application.LeaseWatch { return watch },
		LivenessPolicy{HeartbeatInterval: 250 * time.Millisecond, PeerTimeout: 2 * time.Second},
		func(error) { stopped = true }, ticks, func() time.Time { return start.Add(3 * time.Second) })
	if !stopped || !errors.Is(err, peer.ErrPeerLivenessExpired) {
		t.Fatalf("delayed worker retained expired lease: %v", err)
	}
}

func TestWatchdogToleratesMissedPulsesButReleasesAtSilenceLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		policy := LivenessPolicy{HeartbeatInterval: 250 * time.Millisecond, PeerTimeout: 2 * time.Second}
		input := &watchdogInput{testInput: newTestInput(false)}
		runtime, err := application.NewSessionRuntime(noopEffects{}, input)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := runtime.GrantInbound(t.Context(), control.Event{Kind: control.EventInboundLeaseGranted, SessionID: "s", LeaseID: "l"}, "e", time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := runtime.HandleInputAction(t.Context(), control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: 1}, control.InputAction{Kind: control.InputButtonDown, Code: 1}); err != nil {
			t.Fatal(err)
		}
		if err := runtime.HandleInputAction(t.Context(), control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: 2}, control.InputAction{Kind: control.InputKeyDown, Code: 30}); err != nil {
			t.Fatal(err)
		}
		if input.pressed != 2 {
			t.Fatal("expected held key and button", input.pressed)
		}
		done := make(chan error, 1)
		go func() {
			done <- runLeaseWatchdog(t.Context(), runtime.LeaseWatch, policy, func(cause error) { _ = runtime.Fail(t.Context(), cause) }, runtime.ClaimLeaseExpiry)
		}()
		synctest.Wait()
		time.Sleep(7 * policy.HeartbeatInterval)
		if ok, err := runtime.ObserveHeartbeatAhead(t.Context(), "s", time.Now(), policy.PeerTimeout); err != nil || !ok {
			t.Fatal(ok, err)
		}
		renewed := time.Now()
		time.Sleep(policy.PeerTimeout - time.Nanosecond)
		if runtime.LeaseWatch().State != control.StateInboundActive {
			t.Fatal("brief gap lost lease")
		}
		err = <-done
		if !errors.Is(err, peer.ErrPeerLivenessExpired) || time.Since(renewed) != policy.PeerTimeout || input.pressed != 0 || runtime.Snapshot().Control.State != control.StateLocal {
			t.Fatal(err, time.Since(renewed), input.pressed, runtime.Snapshot().Control.State)
		}
	})
}

// Model a suspended scheduler: no peer frames or watchdog delivery until
// resume. A delayed tick must use execution time, even after many short gaps.
func TestRepeatedSchedulerResumeWithHeldKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		input := &watchdogInput{testInput: newTestInput(false)}
		rt, err := application.NewSessionRuntime(noopEffects{}, input)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rt.GrantInbound(t.Context(), control.Event{Kind: control.EventInboundLeaseGranted, SessionID: "s", LeaseID: "l"}, "e", time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := rt.HandleInputAction(t.Context(), control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: 1}, control.InputAction{Kind: control.InputKeyDown, Code: 30}); err != nil {
			t.Fatal(err)
		}
		ticks := make(chan time.Time, 1)
		done := make(chan error, 1)
		policy := LivenessPolicy{HeartbeatInterval: 250 * time.Millisecond, PeerTimeout: 2 * time.Second}
		go func() {
			done <- runLeaseWatchdogTicks(t.Context(), rt.LeaseWatch, policy, func(err error) { _ = rt.Fail(t.Context(), err) }, ticks, time.Now, rt.ClaimLeaseExpiry)
		}()
		for i := range 20 {
			scheduled := time.Now().Add(policy.HeartbeatInterval)
			time.Sleep(time.Duration(500+75*i) * time.Millisecond)
			ticks <- scheduled
			synctest.Wait()
			if input.pressed != 1 || len(done) != 0 {
				t.Fatal("premature retirement", i)
			}
			if ok, err := rt.ObserveHeartbeatAhead(t.Context(), "s", time.Now(), policy.PeerTimeout); !ok || err != nil {
				t.Fatal(i, err)
			}
		}
		scheduled := time.Now().Add(policy.HeartbeatInterval)
		time.Sleep(3 * time.Second)
		ticks <- scheduled
		synctest.Wait()
		if len(done) != 1 || !errors.Is(<-done, peer.ErrPeerLivenessExpired) || input.pressed != 0 || rt.LeaseWatch().State != control.StateLocal {
			t.Fatal("expired lease retained input", input.pressed)
		}
	})
}
