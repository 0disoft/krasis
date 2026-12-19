//go:build desktop && (linux || windows)

package workspacehost

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/productpanel"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// At most one observation in flight. Disk/package inspection never blocks
// connection refresh and has no authority over the updater.
type updateReporter struct {
	mu                   sync.Mutex
	next                 time.Time
	phase                string
	checked              time.Time
	installed, candidate int
}

func (s *WorkspaceService) reportProgress(v productpanel.BridgeSnapshot, state string) productpanel.BridgeSnapshot {
	if s.ctx == nil || s.control == "" || s.ctx.Err() != nil {
		return v
	}
	r := &s.reporter
	if !r.mu.TryLock() {
		return v
	}
	phase := v.UpdatePhase
	if phase == "" || state == "APPROVAL" {
		phase = state
	}
	switch phase {
	case "", "UNCONFIGURED", "UNAVAILABLE":
		phase = "IDLE"
	case "INSTALL_FAILED":
		phase = "FAILED"
	case "APPLYING":
		phase = "INSTALLING"
	}
	now := time.Now()
	if r.phase == phase && now.Before(r.next) {
		r.mu.Unlock()
		return v
	}
	refreshDisk := r.phase != phase || now.Sub(r.checked) >= time.Minute
	r.next, r.phase = now.Add(4*time.Second), phase
	go func() {
		defer r.mu.Unlock()
		ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
		defer cancel()
		client, err := localapi.OpenClient(s.control)
		if err != nil {
			return
		}
		runtime, err := client.Runtime(ctx)
		if err != nil || runtime.Generation < peerupdate.DesktopUpdateGeneration || runtime.Protocol != localapi.AgentProtocol {
			return
		}
		d := s.desktopVersions(ctx, refreshDisk)
		if refreshDisk {
			r.checked = now
		}
		d.App = localapi.AgentGeneration
		d.Phase = phase
		if !d.Valid() {
			return
		}
		// Reports expire by themselves. The next refresh retries a missed report.
		_, _ = client.Update(ctx, localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "REPORT_DESKTOP", Desktop: &d})
	}()
	return v
}

// UpdateHistory exposes local observations only. No peer request or refresh.
func (s *WorkspaceService) UpdateHistory() ([]appsettings.UpdateEntry, error) {
	entries, err := appsettings.UpdateHistory(s.base)
	if err != nil {
		return nil, os.ErrInvalid
	}
	return entries, nil
}

// Only a hint. The renderer still reads the validated platform snapshot.
// Call after releasing the updater lock, never on the input path.
func (s *WorkspaceService) notifyUpdateChanged() {
	if s.ctx == nil || s.ctx.Err() != nil {
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit("krasis:update-changed")
	}
}
