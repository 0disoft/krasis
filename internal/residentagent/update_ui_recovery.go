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
	if !pending() {
		return nil
	}
	check, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	superseded := errors.New("workspace recovery superseded")
	err = stage(check, func(path string) error {
		if !pending() || check.Err() != nil {
			return superseded
		}
		return start(path, token)
	})
	if errors.Is(err, superseded) {
		return nil
	}
	return err
}
