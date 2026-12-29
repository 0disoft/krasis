package agent

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/cleanupresult"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/wininput"
)

type stalledHook struct {
	calls int
	err   error
}

func (h *stalledHook) RunWithBoundary(_ context.Context, _ *wininput.SourceSession, _ wininput.BoundaryObserver, ready func()) error {
	h.calls++
	ready()
	return h.err
}

func TestCaptureRestartRequiresProofAndLiveLease(t *testing.T) {
	proof := cleanupresult.Confirm(wininput.ErrCaptureUnresponsive)
	for _, tc := range []struct {
		name   string
		err    error
		sealed bool
		calls  int
	}{
		{"limit", proof, false, 3},
		{"sealed", proof, true, 1},
		{"uncertain", errors.Join(proof, errors.New("unhook failed")), false, 1},
		{"other", cleanupresult.Confirm(errors.New("display changed")), false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, err := wininput.NewSourceSession(4, &recordingSourceSink{})
				if err != nil {
					t.Fatal(err)
				}
				hook := &stalledHook{err: tc.err}
				ready := 0
				watch := func() application.LeaseWatch {
					return application.LeaseWatch{State: control.StateLocal, Sealed: tc.sealed}
				}
				err = runRecoveringSource(t.Context(), hook, s, nil, watch, nil, func() { ready++ })
				if err != tc.err || ready != 1 || hook.calls != tc.calls {
					t.Fatalf("calls %d ready %d err %v", hook.calls, ready, err)
				}
			})
		})
	}
}
func TestCaptureRestartRollingWindow(t *testing.T) {
	var b SourceRestartBudget
	start := time.Unix(1, 0)
	if !b.Admit(start) || !b.Admit(start.Add(time.Second)) || b.Admit(start.Add(29*time.Second)) || !b.Admit(start.Add(30*time.Second)) || b.Admit(start.Add(30*time.Second)) {
		t.Fatal("restart window")
	}
}

func TestWaylandGrantRecoveryWaitsForExactPendingLease(t *testing.T) {
	for _, mode := range []string{"retired", "stuck", "sealed", "replaced", "active", "no receipt", "no pending"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, err := wininput.NewSourceSession(4, &recordingSourceSink{})
				if err != nil {
					t.Fatal(err)
				}
				hook := &stalledHook{err: cleanupresult.Confirm(wininput.ErrWaylandGrantTimeout)}
				if mode == "no receipt" {
					hook.err = wininput.ErrWaylandGrantTimeout
				}
				start := time.Now()
				watch := func() application.LeaseWatch {
					state := application.LeaseWatch{State: control.StatePending, SessionID: "old"}
					if mode == "no pending" {
						return application.LeaseWatch{State: control.StateLocal}
					}
					if time.Since(start) >= 300*time.Millisecond {
						switch mode {
						case "retired", "no receipt":
							return application.LeaseWatch{State: control.StateLocal}
						case "sealed":
							state.Sealed = true
						case "replaced":
							state.SessionID = "new"
						case "active":
							state.State = control.StateOutboundActive
						}
					}
					return state
				}
				ready := 0
				err = runRecoveringSource(t.Context(), hook, s, nil, watch, nil, func() { ready++ })
				calls := 1
				if mode == "retired" {
					calls = 2
				}
				if err != hook.err || hook.calls != calls || ready != 1 || time.Since(start) > wininput.SourceCleanupTimeout+100*time.Millisecond {
					t.Fatal(mode, hook.calls, ready, err, time.Since(start))
				}
			})
		})
	}
}
