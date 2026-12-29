package agent

import (
	"context"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/cleanupresult"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/wininput"
)

// SourceRestartBudget belongs to one capture loop. Planned desktop switches
// do not consume attempts.
type SourceRestartBudget struct{ attempts [2]time.Time }

func (b *SourceRestartBudget) Admit(now time.Time) bool {
	if !b.attempts[0].IsZero() && now.Sub(b.attempts[0]) < 30*time.Second {
		return false
	}
	b.attempts[0], b.attempts[1] = b.attempts[1], now
	return true
}

func runRecoveringSource(ctx context.Context, hook SourceHook, source *wininput.SourceSession, boundary wininput.BoundaryObserver, watch func() application.LeaseWatch, recovering func(bool), ready func()) error {
	if recovering != nil {
		defer recovering(false)
	}
	var budget SourceRestartBudget
	initial := true
	for {
		started := false
		err := hook.RunWithBoundary(ctx, source, boundary, func() {
			started = true
			if initial {
				ready()
				initial = false
			} else if ctx.Err() == nil {
				source.ResumeCapture()
				if recovering != nil {
					recovering(false)
				}
			}
		})
		grantExpired := errors.Is(err, wininput.ErrWaylandGrantTimeout)
		if !started || ctx.Err() != nil || !cleanupresult.Confirmed(err) || (!grantExpired && !errors.Is(err, wininput.ErrCaptureUnresponsive)) || !budget.Admit(time.Now()) {
			return err
		}
		// Only a joined owner may invalidate a generation. The normal return
		// controller must finish the peer revoke before another owner starts.
		before := watch()
		if before.Sealed || !source.PauseRetiredCapture() {
			return err
		}
		if recovering != nil {
			recovering(true)
		}
		cleanup, cancel := context.WithTimeout(ctx, wininput.SourceCleanupTimeout)
		// Wayland has already released the grab. Keep activation fenced while
		// the peer rejects the request or a late grant is aborted. Never let
		// the old grant reach a new capture owner.
		if grantExpired && !waitForGrantRetirement(cleanup, before, watch) {
			cancel()
			return err
		}
		for source.LocalReturnPending() {
			if Wait(cleanup, 10*time.Millisecond) != nil {
				cancel()
				return err
			}
		}
		cancel()
		if !source.PauseCapture() || Wait(ctx, 100*time.Millisecond) != nil {
			return err
		}
		state := watch()
		if state.Sealed || (state.State != control.StateLocal && state.State != control.StateInboundActive) {
			return err
		}
	}
}

func waitForGrantRetirement(ctx context.Context, first application.LeaseWatch, watch func() application.LeaseWatch) bool {
	if first.State != control.StatePending || first.SessionID == "" || first.Sealed {
		return false
	}
	for ctx.Err() == nil {
		state := watch()
		if state.Sealed {
			return false
		}
		if state.State == control.StateLocal {
			return true
		}
		if state.State != control.StatePending || state.SessionID != first.SessionID || Wait(ctx, 10*time.Millisecond) != nil {
			return false
		}
	}
	return false
}
