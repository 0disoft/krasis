package residentagent

import (
	"context"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/launchrecord"
)

// Give the replacement workspace time to register. The scheduled task leaves
// a responding agent alone, so a lost UI handoff needs one local recovery.
func recoverUpdatedUI(ctx context.Context, base string, generation int, grace time.Duration,
	stage func(context.Context, func(string) error) error, start func(string, string) error) error {
	old, err := launchrecord.Load(base)
	if err != nil || old.Generation >= generation {
		return nil
	}
	token, err := appsettings.RecoveryToken(base)
	if err != nil || !appsettings.RecoveryCurrent(base, token) {
		return nil
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil
	case <-timer.C:
	}
	pending := func() bool {
		current, err := launchrecord.Load(base)
		if err != nil || current != old || ctx.Err() != nil || !appsettings.RecoveryCurrent(base, token) {
			return false
		}
		resume, err := appsettings.LoadResume(base)
		return err == nil && !resume.ManualStop
	}
	return recoverVerifiedUI(ctx, pending, stage, func(path string) error { return start(path, token) })
}

// Bundle verification can outlive its deadline on a busy PC. Retry only a
// timed-out verification, never a launch whose outcome might be unknown.
func recoverVerifiedUI(ctx context.Context, pending func() bool, stage func(context.Context, func(string) error) error, launch func(string) error) error {
	for _, budget := range []time.Duration{15 * time.Second, time.Minute} {
		if ctx.Err() != nil || !pending() {
			return nil
		}
		check, cancel := context.WithTimeout(ctx, budget)
		attempted, superseded := false, false
		err := stage(check, func(path string) error {
			if !pending() {
				superseded = true
				return context.Canceled
			}
			if err := check.Err(); err != nil {
				return err
			}
			attempted = true
			return launch(path)
		})
		cancel()
		if superseded {
			return nil
		}
		if attempted || !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
	}
	return context.DeadlineExceeded
}
