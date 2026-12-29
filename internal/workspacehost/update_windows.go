//go:build windows && desktop

package workspacehost

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/productpanel"
	"golang.org/x/sys/windows"
)

func updateBundleDirectory(self string) string {
	if filepath.Base(self) == "krasis-control.exe" {
		return filepath.Dir(self)
	}
	if filepath.Base(self) == "krasis.exe" {
		if info, err := os.Stat(filepath.Join(filepath.Dir(self), "BUILD.json")); err == nil && info.Mode().IsRegular() {
			return filepath.Dir(self)
		}
	}
	return filepath.Join(filepath.Dir(self), "peer-update")
}

func prepareUpdatedWorkspace(ctx context.Context, base, control string, startup productpanel.Startup, launch productpanel.WorkspaceUpdateLaunch, ready func(context.Context)) error {
	revision := ""
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				revision = s.Value
			}
		}
	}
	return prepareUpdatedWorkspaceWithRevision(ctx, base, control, startup, launch, revision, ready)
}

func prepareUpdatedWorkspaceWithRevision(ctx context.Context, base, control string, startup productpanel.Startup, launch productpanel.WorkspaceUpdateLaunch, revision string, ready func(context.Context)) error {
	if revision == "" || revision != launch.Revision {
		return errors.New("unexpected Workspace build")
	}
	if err := waitUpdateParent(launch.WaitPID); err != nil {
		reportFailedWorkspaceUpdate(ctx, control, launch)
		return err
	}
	log, _ := productlog.Open(base, "control")
	defer log.Close()
	log.Event("update_parent_exited")
	ctx = productlog.WithUpdateLogger(ctx, log)
	// The launcher can still hold a read pin on the product root. This write
	// needs delete sharing on that directory, so wait for the launcher first.
	if err := resumeWorkspaceRecovery(ctx, func() error { return appsettings.PauseRecovery(base, false) }); err != nil {
		log.Event("workspace_update_recovery_settings_failed")
		reportFailedWorkspaceUpdate(ctx, control, launch)
		return err
	}
	if launch.Alias != "" && launch.Fingerprint != "" {
		ctx = localapi.WithPeerFingerprint(ctx, launch.Fingerprint)
	}
	if err := startup.Ensure(ctx); err != nil {
		if !errors.Is(err, productpanel.ErrStartupBusy) {
			reportFailedWorkspaceUpdate(ctx, control, launch)
		}
		// Keep the verified replacement UI available for diagnosis and manual
		// recovery. Its managed startup will show the same failure to the user.
		return nil
	}
	// Only an installed, verified protected-input upgrade can use the fast
	// path. Busy, cancelled and failed installs stay with normal UI recovery.
	if ready != nil && startup.InputAttempt != nil && startup.InputAttempt() == "ok" {
		log.Event("update_agent_ready")
		ready(ctx)
	}
	return nil
}

// A short-lived directory or file pin can still conflict after the launcher exits.
func resumeWorkspaceRecovery(ctx context.Context, write func() error) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	var err error
	for ctx.Err() == nil {
		err = write()
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return err
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
		}
	}
	return errors.Join(err, ctx.Err())
}

func reportFailedWorkspaceUpdate(ctx context.Context, control string, launch productpanel.WorkspaceUpdateLaunch) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if client, err := localapi.OpenClient(control); err == nil {
		_ = productpanel.ReportFailedUpdatedWorkspace(cleanup, client, launch)
	}
}

// Waiting is read-only and bounded. It avoids the old Workspace single-instance
// handler swallowing the replacement process before the old UI has quit.
func waitUpdateParent(pid uint32) error {
	if pid == 0 {
		return nil
	}
	if pid == uint32(os.Getpid()) {
		return errors.New("cannot wait on self")
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	result, err := windows.WaitForSingleObject(h, 45000)
	if err != nil {
		return err
	}
	if result != windows.WAIT_OBJECT_0 {
		return errors.New("previous Workspace did not exit")
	}
	return nil
}

func (s *WorkspaceService) runUpdateReceiver() {
	handoff := false
	defer func() {
		s.jobs.Done()
		if handoff {
			s.quit()
		}
	}()
	timer := time.NewTicker(1500 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
			if s.managed.ApplyReceivedUpdate(s.receiver) {
				handoff = true
				return
			}
		}
	}
}
