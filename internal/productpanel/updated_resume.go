package productpanel

import (
	"context"
	"encoding/hex"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
)

// Owned by DesktopLifecycle.gate. The existing native loop drives this request;
// no renderer timer, new worker or persisted command can replay it.
type updatedWorkspaceResume struct {
	launch         WorkspaceUpdateLaunch
	attempts       int
	next, deadline time.Time
	uncertain      bool
	accepted       bool
}

func (b *DesktopLifecycle) SetUpdatedWorkspaceResume(v WorkspaceUpdateLaunch) error {
	b.gate.Lock()
	defer b.gate.Unlock()
	if v.Alias == "" { // Public releases never invent a connection.
		return nil
	}
	revision, err := hex.DecodeString(v.Revision)
	if err != nil || len(revision) != 20 || len(v.Alias) > 256 {
		return ErrAgentIncompatible
	}
	if v.Fingerprint != "" {
		fp, err := hex.DecodeString(v.Fingerprint)
		if err != nil || len(fp) != 32 {
			return ErrAgentIncompatible
		}
	}
	b.updatedResume = &updatedWorkspaceResume{launch: v}
	return nil
}

// PinSavedUpdate is used before UI startup when no active session could
// supply a peer to the launcher. Never infer identity from an alias alone.
func (b *DesktopLifecycle) PinSavedUpdate(v WorkspaceUpdateLaunch, saved appsettings.Resume) bool {
	if v.Alias != "" || v.Fingerprint != "" || saved.ManualStop || !validBridgePeer(saved.Alias, saved.Fingerprint) {
		return false
	}
	v.Alias, v.Fingerprint = saved.Alias, saved.Fingerprint
	return b.SetUpdatedWorkspaceResume(v) == nil
}

// ResumePreparedUpdate runs immediately after the replacement verifies the
// new agent, before shell and window setup. The same lifecycle retains any
// accepted or uncertain request, so UI startup cannot replay it.
func (b *DesktopLifecycle) ResumePreparedUpdate(ctx context.Context) {
	b.gate.Lock()
	defer b.gate.Unlock()
	r := b.updatedResume
	if r == nil || r.launch.Fingerprint == "" || !r.deadline.IsZero() || b.pendingInput != nil ||
		b.stopped.Load() || b.updateHandedOff || ctx.Err() != nil || b.ctx.Err() != nil {
		return
	}
	attempt, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	b.resumeReadyUpdate(attempt)
}

func (b *DesktopLifecycle) resumeReadyUpdate(ctx context.Context) BridgeSnapshot {
	value := NewDesktopBridge(ctx, b.open).Refresh()
	if value.Code == "ok" && value.State == "LOCAL" && ctx.Err() == nil && !b.stopped.Load() {
		now := time.Now()
		b.startUpdatedResumeWindow(now)
		value, _ = b.resumeUpdatedConnection(ctx, now, value, true)
		b.save(value)
	}
	return value
}

// Caller owns the lifecycle gate. Initial preparation has its own startup
// budget; polling and later retries must never renew the reconnect window.
func (b *DesktopLifecycle) startUpdatedResumeWindow(now time.Time) {
	if b.pendingInput != nil {
		return // The reconnect budget starts after verified installation completion.
	}
	if r := b.updatedResume; r != nil && r.deadline.IsZero() {
		r.deadline = now.Add(90 * time.Second)
	}
}

func transientUpdateStartup(err error) bool {
	return errors.Is(err, ErrStartupBusy) || errors.Is(err, ErrAgentNotReady) ||
		errors.Is(err, localapi.ErrUnavailable) || errors.Is(err, localapi.ErrTransport) ||
		errors.Is(err, context.DeadlineExceeded)
}

// Return handled while this request owns recovery. An accepted CONNECT waits
// for the supervisor; an uncertain reply permits only read-only observation.
func (b *DesktopLifecycle) resumeUpdatedConnection(ctx context.Context, now time.Time, value BridgeSnapshot, agentPrepared bool) (BridgeSnapshot, bool) {
	r := b.updatedResume
	if r == nil {
		return value, false
	}
	stop := func(code string) (BridgeSnapshot, bool) {
		b.updatedResume = nil
		if code == "stale_peer" {
			b.recovery.Stop()
		}
		value.Code = code
		return value, true
	}
	if b.ctx.Err() != nil || ctx.Err() != nil || b.updateHandedOff {
		return stop("cancelled")
	}
	fence := func(code string) (BridgeSnapshot, bool) {
		b.recovery.Alias, b.recovery.Fingerprint = r.launch.Alias, r.launch.Fingerprint
		b.recovery.uncertain = true
		return stop(code)
	}
	if r.deadline.IsZero() {
		return value, true
	}
	if b.recovery.uncertain {
		// Another gate-owned maintenance continuation possibly sent first.
		// Transfer observation to ordinary recovery, never replay from here.
		b.updatedResume = nil
		return value, false
	}
	if b.recovery.blocked {
		return stop("cancelled")
	}
	// Pin legacy received-update launches on their first complete trust read.
	// New direct-launch requests already supply the pre-update fingerprint.
	verifiedPeer := false
	if value.Code == "ok" {
		fp, ok := (resumeTarget{r.launch.Alias, r.launch.Fingerprint}).resolve(value.Peers)
		if !ok {
			return stop("stale_peer")
		}
		if r.launch.Fingerprint == "" {
			r.launch.Fingerprint = fp
		}
		verifiedPeer = true
	}
	if (r.uncertain || r.accepted) && (resumeTarget{r.launch.Alias, r.launch.Fingerprint}).permissionExpired(value) {
		b.recovery.Stop()
		return stop("ok")
	}
	switch value.State {
	case "CONNECTED", "CONNECTING", "RECONNECTING":
		if (value.Code == "ok" || value.PeerAlias != "") && value.PeerAlias != r.launch.Alias {
			return stop("stale_peer")
		}
		if value.State == "CONNECTED" && verifiedPeer {
			b.updatedResume = nil
			return value, false
		}
	case "LOCAL", "UNKNOWN":
	case "FAULTED":
		if r.uncertain || r.accepted {
			return fence("outcome_unknown")
		}
		return stop("recovery_required")
	default:
		return stop("agent_busy") // Never interrupt pairing.
	}
	if !now.Before(r.deadline) {
		if r.uncertain || r.accepted && (value.State == "LOCAL" || value.State == "UNKNOWN") {
			// Keep the no-replay fence when the bounded update monitor ends.
			return fence("outcome_unknown")
		}
		if value.Code == "ok" && verifiedPeer && (value.State == "CONNECTING" || value.State == "RECONNECTING") {
			// Only management confirmation expired. Keep observing an accepted
			// dispatch even after this window, without masking the live state.
			if r.accepted {
				return fence("ok")
			}
			return stop("ok")
		}
		return stop("recovery_exhausted")
	}
	if value.State != "LOCAL" && value.State != "UNKNOWN" {
		return value, true
	}
	if r.uncertain || r.accepted {
		value.Code = "outcome_unknown"
		return value, true
	}
	if now.Before(r.next) {
		return value, true
	}
	if r.attempts >= 3 {
		return stop("recovery_exhausted")
	}
	r.attempts++
	r.next = now.Add(5 * time.Second)
	attempt, cancel := context.WithDeadline(ctx, r.deadline)
	defer cancel()
	if !agentPrepared {
		if err := b.startup(attempt); err != nil {
			return b.failedStartup(attempt, err), true
		}
	}
	client, err := b.open()
	if err != nil || client == nil {
		return bridgeFailure("unavailable"), true
	}
	runtime, ok := client.(interface {
		Runtime(context.Context) (localapi.RuntimeInfo, error)
	})
	if !ok {
		return stop("agent_incompatible")
	}
	info, err := runtime.Runtime(attempt)
	if err != nil {
		return bridgeFailure("unavailable"), true
	}
	if info.Protocol != localapi.AgentProtocol || info.Generation != localapi.AgentGeneration || info.Build != r.launch.Revision {
		return stop("agent_incompatible")
	}
	// Refresh after Ensure; it includes a complete trust read and rejects
	// ambiguous aliases. Resume rechecks this pin again at dispatch.
	bridge := NewDesktopBridge(attempt, func() (Client, error) { return client, nil })
	// resumeReadyUpdate already refreshed after Ensure. Resume itself still
	// checks LOCAL and re-reads trust immediately before dispatch.
	if !agentPrepared || !verifiedPeer {
		value = bridge.Refresh()
		if value.Code != "ok" {
			return value, true
		}
	}
	fp, trusted := (resumeTarget{r.launch.Alias, r.launch.Fingerprint}).resolve(value.Peers)
	if !trusted {
		return stop("stale_peer")
	}
	if r.launch.Fingerprint == "" {
		r.launch.Fingerprint = fp
	}
	if value.State != "LOCAL" {
		return value, true
	}
	if b.stopped.Load() || attempt.Err() != nil {
		return stop("cancelled")
	}
	value = bridge.Resume(r.launch.Alias, r.launch.Fingerprint)
	switch value.Code {
	case "ok":
		r.accepted = true
		if b.UpdateResumeStarted != nil {
			b.UpdateResumeStarted(attempt, value, r.launch.Fingerprint)
		}
	case "outcome_unknown":
		r.uncertain = true
	case "cancelled":
		b.updatedResume = nil
		b.recovery.Stop()
	case "stale_peer", "invalid_peer", "recovery_required", "agent_incompatible":
		b.updatedResume = nil
	}
	return value, true
}
