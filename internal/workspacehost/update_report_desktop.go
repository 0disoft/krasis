//go:build desktop && (linux || windows)

package workspacehost

import (
	"context"
	"os"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/productpanel"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *WorkspaceService) reportProgress(v productpanel.BridgeSnapshot, state string) productpanel.BridgeSnapshot {
	if s.ctx == nil || s.control == "" || s.ctx.Err() != nil {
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
	s.reporter.submit(s.ctx, phase, func(ctx context.Context, refreshDisk bool) bool {
		client, err := localapi.OpenClient(s.control)
		if err != nil {
			return false
		}
		runtime, err := client.Runtime(ctx)
		if err != nil || runtime.Generation < peerupdate.DesktopUpdateGeneration || runtime.Protocol != localapi.AgentProtocol {
			return false
		}
		d := s.desktopVersions(ctx, refreshDisk)
		d.App = localapi.AgentGeneration
		d.Phase = phase
		if !d.Valid() {
			return false
		}
		// Reports expire by themselves. The next refresh retries a missed report.
		request := localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "REPORT_DESKTOP", Desktop: &d}
		if runtime.Generation >= peerupdate.UpdateEvidenceGeneration && v.RecoveredInstance != "" && v.RecoveredInstance == runtime.Instance && v.ActiveFingerprint != "" {
			request.Action, request.Peer, request.ID = "REPORT_RECOVERY", v.ActiveFingerprint, runtime.Instance
		}
		result, err := client.Update(ctx, request)
		return err == nil && result.Code == "ok"
	})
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
