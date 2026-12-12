//go:build linux && desktop

package workspacehost

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/launcher"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/productpanel"
	"github.com/0disoft/krasis/internal/winlifecycle"
)

// The packaged watcher owns the budget. UI actions invalidate an outstanding
// observation without waiting for diagnostics or the retiring process.
type faultWatch struct {
	epoch     atomic.Uint64
	progress  atomic.Int32
	exporting atomic.Bool
	seen      uint64
	instance  string
	budget    productpanel.AutomaticRecovery
}

func (w *faultWatch) reset() {
	w.epoch.Add(1)
	w.progress.Store(0)
}

func (w *faultWatch) next(now time.Time, peer appsettings.Resume, instance string) string {
	epoch := w.epoch.Load()
	if w.seen != epoch || w.budget.Fingerprint != peer.Fingerprint || w.budget.Alias != peer.Alias {
		w.seen = epoch
		w.budget.Reset()
		w.budget.Alias, w.budget.Fingerprint = peer.Alias, peer.Fingerprint
		w.instance = ""
	}
	if w.budget.Attempts >= 3 {
		w.progress.Store(-1)
		return ""
	}
	if w.instance != instance {
		// A new process gets a fresh diagnostic, but not three more attempts.
		w.instance = instance
		w.budget.NewFaultSource()
	}
	action := w.budget.Next(now, productpanel.View{State: "FAULTED"})
	attempt := w.budget.Attempts
	if action != "auto_recover" {
		attempt++
	}
	w.progress.Store(int32(attempt))
	return action
}

func (w *faultWatch) diagnose(ctx context.Context, base string) {
	if !w.exporting.CompareAndSwap(false, true) {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer w.exporting.Store(false)
		if _, err := productlog.Export(base); err != nil {
			fmt.Fprintln(os.Stderr, "Krasis could not save local recovery diagnostics")
		}
	}()
	select {
	case <-done:
	case <-ctx.Done():
	case <-time.After(6 * time.Second):
	}
}

func (s *WorkspaceService) recoverFault(ctx context.Context, peer appsettings.Resume) bool {
	w := &s.faultWatch
	epoch := w.epoch.Load()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return false
	}
	info, err := client.Runtime(ctx)
	if err != nil || info.Protocol != localapi.AgentProtocol || info.Generation != localapi.AgentGeneration {
		return false
	}
	d, err := client.Diagnostics(ctx)
	if err != nil || d.Counters["saved_fault_recoverable"] != 1 || w.epoch.Load() != epoch {
		w.progress.Store(0)
		return false
	}
	if !client.DeviceFilesReadyForMaintenance(ctx) {
		return false
	}
	switch w.next(time.Now(), peer, info.Instance) {
	case "auto_diagnose":
		w.diagnose(ctx, s.base)
		return false
	case "auto_recover":
		ready, err := winlifecycle.LinuxSessionReady(ctx)
		if err != nil || !ready || !s.mayRecoverAgent() || epoch != w.epoch.Load() {
			return false
		}
		saved, err := appsettings.LoadResume(s.base)
		if err != nil || saved != peer {
			return false
		}
		if !retirePackagedAgent(ctx, client, info.Instance, "") {
			return false
		}
		return launcher.EnsureAgentAfterUpgrade(ctx, s.base, s.self, info.Instance) == nil && epoch == w.epoch.Load()
	}
	return false
}

func (s *WorkspaceService) mayRecoverAgent() bool {
	switch s.PackageUpdateStatus().State {
	case "CHECKING", "INSTALLING", "RESTARTING":
		return false
	}
	return true
}
