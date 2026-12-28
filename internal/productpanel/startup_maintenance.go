package productpanel

import (
	"context"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
)

func (s Startup) maintenanceCompatible(info localapi.RuntimeInfo, allowOlder bool) bool {
	return info.Protocol == localapi.AgentProtocol && (info.Generation == s.Generation && info.Build == s.Revision || allowOlder && info.Generation > 0 && info.Generation < s.Generation)
}

// Preflight happens before disconnect: never interrupt a session for an invalid
// bundle, an unknown/newer agent, pairing, or an initial optional installation.
func (s Startup) LaunchMaintenanceNeeded(ctx context.Context) (bool, error) {
	inputUpdate := false
	if s.InputProbe != nil {
		inputUpdate = s.InputProbe(ctx) == "UPDATE_REQUIRED"
	} else if s.InputSetup != nil {
		inputUpdate = s.InputSetup() == "UPDATE_REQUIRED"
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	client, err := s.Open()
	if errors.Is(err, localapi.ErrUnavailable) || errors.Is(err, localapi.ErrTransport) {
		if !inputUpdate {
			return false, nil
		}
		return true, s.Verify()
	}
	if err != nil {
		return false, err
	}
	info, err := client.Runtime(ctx)
	// A saved endpoint outlives a normally stopped agent. Opening its client
	// is not proof of a live owner; Ensure/maintenance still check the lease.
	if errors.Is(err, localapi.ErrUnavailable) || errors.Is(err, localapi.ErrTransport) {
		if !inputUpdate {
			return false, nil
		}
		return true, s.Verify()
	}
	if err != nil {
		return false, err
	}
	if !s.maintenanceCompatible(info, true) {
		return false, ErrAgentIncompatible
	}
	if !inputUpdate && info.Generation == s.Generation {
		return false, nil
	}
	if err := s.Verify(); err != nil {
		return false, err
	}
	status, err := client.Status(ctx)
	if err != nil {
		return false, err
	}
	switch status.State {
	case "LOCAL", "FAULTED", "CONNECTED", "CONNECTING", "RECONNECTING":
		return true, nil
	default:
		return false, ErrAgentBusy
	}
}

// Only Run's initial startup uses maintenance. Polling/recovery never repeats
// consent or disconnects a working session to refresh the installation.
func (b *DesktopLifecycle) initialize(ctx context.Context, initial BridgeSnapshot) BridgeSnapshot {
	if b.StartupMaintenanceNeeded != nil && b.StartupMaintenance != nil {
		needed, err := b.StartupMaintenanceNeeded(ctx)
		if err != nil {
			return b.failedStartup(ctx, err)
		}
		if needed {
			value := b.refreshProtectedInput(ctx, initial, b.StartupMaintenance)
			if b.pendingInput != nil {
				b.pendingInput.startup = true
			}
			prepared := value.Code == "ok" || value.agentPrepared
			if prepared && ctx.Err() == nil && b.StartupReady != nil {
				b.StartupReady()
			}
			if prepared && ctx.Err() == nil && b.StartupResume != nil {
				resumeValue := value
				// Login resume requires a current ordinary-agent observation. Only
				// replace an installer code, never a rejected/uncertain reconnect.
				if value.agentPrepared && value.Code == value.InputRefreshCode && value.ReconnectCode == "not_attempted" {
					resumeValue = NewDesktopBridge(ctx, b.open).Refresh()
				}
				resumed := b.runSavedResume(ctx, resumeValue, b.StartupResume)
				resumed.InputRefreshCode, resumed.ReconnectCode = value.InputRefreshCode, value.ReconnectCode
				value = resumed
			}
			return value
		}
	}
	// On a fresh pinned handoff, resume under the same gate as Ensure.
	// Desktop registration can block on Windows shell and task scheduler calls.
	if r := b.updatedResume; r != nil && r.deadline.IsZero() && b.pendingInput == nil {
		if err := b.ensureAgent(ctx); err != nil {
			return b.failedStartup(ctx, err)
		}
		value := NewDesktopBridge(ctx, b.open).Refresh()
		if value.Code == "ok" && value.State == "LOCAL" && ctx.Err() == nil && !b.stopped.Load() {
			now := time.Now()
			b.startUpdatedResumeWindow(now)
			value, _ = b.resumeUpdatedConnection(ctx, now, value, true)
			b.save(value)
		}
		if b.StartupReady != nil && ctx.Err() == nil {
			b.StartupReady()
		}
		return value
	}
	if err := b.startup(ctx); err != nil {
		return b.failedStartup(ctx, err)
	}
	value := NewDesktopBridge(ctx, b.open).Refresh()
	if b.StartupResume != nil {
		value = b.runSavedResume(ctx, value, b.StartupResume)
	}
	return value
}
