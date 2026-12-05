package residentagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/agentlifecycle"
)

func TestInputMonitorRecoveryWaitsForNewAdmissionAndRetirement(t *testing.T) {
	for _, cleanupFailed := range []bool{false, true} {
		name := "clean"
		if cleanupFailed {
			name = "failed-retirement"
		}
		t.Run(name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
			defer stop()
			gate := agentlifecycle.NewInputGate()
			gate.SetReady(true)
			started, retired := make(chan struct{}, 2), make(chan struct{})
			cleanup := errors.New("failed input retirement")
			calls := 0
			o := &Operations{
				inputGate: gate, root: ctx, sessionDone: make(chan struct{}), counters: map[string]uint64{},
				runner: func(attempt context.Context, _ string, _ agent.SupervisorObserver) error {
					calls++
					started <- struct{}{}
					if calls == 2 {
						return nil
					}
					<-attempt.Done()
					close(retired)
					if cleanupFailed {
						return errors.Join(context.Cause(attempt), cleanup)
					}
					return context.Cause(attempt)
				},
			}
			done := make(chan error, 1)
			go func() {
				done <- o.runWithProtectedRecovery(ctx, "peer", &sessionObserver{operations: o, done: o.sessionDone},
					func() bool { return false }, func(context.Context, time.Duration) error { return errors.New("unexpected generic input retry") })
			}()
			receive := func(ch <-chan struct{}) {
				t.Helper()
				select {
				case <-ch:
				case <-ctx.Done():
					t.Fatal("missing input attempt transition")
				}
			}
			receive(started)
			gate.SetReady(false)
			receive(retired)
			if !cleanupFailed {
				select {
				case <-started:
					t.Fatal("started replacement with an unverified desktop")
				case <-time.After(20 * time.Millisecond):
				}
				gate.SetReady(true)
				receive(started)
			}
			select {
			case err := <-done:
				if cleanupFailed && !errors.Is(err, cleanup) || !cleanupFailed && err != nil {
					t.Fatalf("unexpected session result %v", err)
				}
			case <-ctx.Done():
				t.Fatal("monitor recovery did not finish")
			}
		})
	}
}
