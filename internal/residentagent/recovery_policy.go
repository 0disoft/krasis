package residentagent

import (
	"context"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/truststore"
	"github.com/0disoft/krasis/internal/wininput"
)

// Capture the target separately from live session state. This also distinguishes
// an initial pinned handoff from a target removed while preflight was running.
type connectionIntent struct {
	request localapi.OperationRequest
	saved   appsettings.Resume
}

// The saved intent outlives a transport. An automatic caller may narrow it
// to a specific peer but must never redirect it or undo a stop.
func (o *Operations) resolveResumeLocked(intent *connectionIntent) string {
	req := &intent.request
	if o.manualStop {
		return "resume_cancelled"
	}
	if o.localAppData == "" {
		return ""
	}
	saved, err := appsettings.LoadResume(o.localAppData)
	if err != nil {
		o.recordLocked("resume_read_failed")
		return "resume_unavailable"
	}
	if saved.ManualStop {
		o.manualStop = true
		return "resume_cancelled"
	}
	// A pinned handoff may precede the first saved connection. Pausing the
	// unattended watcher does not revoke that handoff or rearm the watcher.
	if saved == (appsettings.Resume{}) && req.Fingerprint != "" && intent.saved == saved {
		return ""
	}
	if saved.Alias != req.PeerAlias || saved.Fingerprint == "" || (req.Fingerprint != "" && saved.Fingerprint != req.Fingerprint) {
		return "resume_cancelled"
	}
	paused, err := appsettings.RecoveryPaused(o.localAppData)
	if err != nil {
		o.recordLocked("resume_read_failed")
		return "resume_unavailable"
	}
	if paused {
		return "resume_cancelled"
	}
	intent.saved = saved
	req.Fingerprint = saved.Fingerprint
	return ""
}

// Both desktop requests and the peer retry watcher enter under o.mu. Only
// the owner of an empty session slot may run preflight and launch a runner.
func (o *Operations) admitConnectionLocked(ctx context.Context, intent *connectionIntent) string {
	req := intent.request
	if o.inputSwitch != nil {
		return "input_switch_busy"
	}
	if code := o.connectionAdmissionLocked(ctx, req); code != "" {
		return code
	}
	if o.sessionDone != nil {
		o.recordLocked("already_active")
		return "already_active"
	}
	if req.AutomaticResume {
		return o.resolveResumeLocked(intent)
	}
	return ""
}

func (o *Operations) preflightConnectionLocked(ctx context.Context, intent connectionIntent) string {
	req := intent.request
	if code := o.checkConnectionLocked(ctx, req, false); code != "" {
		return code
	}
	// The durable decision can change outside this process during preflight.
	if req.AutomaticResume {
		if code := o.resolveResumeLocked(&intent); code != "" {
			return code
		}
		if ctx.Err() != nil || o.root.Err() != nil {
			return "operation_cancelled"
		}
	}
	return ""
}

func (o *Operations) recoverableFaultLocked(outcome *sessionOutcome, err error, cancelled bool) bool {
	return outcome.failed && outcome.connected && !cancelled && !o.manualStop &&
		o.resumeState == "SAVED" && o.root.Err() == nil &&
		!errors.Is(err, wininput.ErrEmergencyRelease) && !errors.Is(err, agent.ErrSessionTrustRevoked) &&
		!errors.Is(err, agent.ErrSessionTrustMissing) && !errors.Is(err, truststore.ErrPeerRevoked)
}

// Agent-local evidence only. Never use history to authorize a connection.
// Reasons come from the fixed productlog vocabulary, never peer data.
type recoveryHistory struct {
	connectedAt, failedAt time.Time
	failure               string
}

func (h *recoveryHistory) failed(code string) {
	h.failedAt, h.failure = time.Now(), code
}

func (h recoveryHistory) report(counters map[string]uint64) {
	if !h.connectedAt.IsZero() {
		counters["last_connected_unix_ms"] = uint64(h.connectedAt.UnixMilli())
	}
	if !h.failedAt.IsZero() {
		counters["last_failure_unix_ms"] = uint64(h.failedAt.UnixMilli())
		counters["last_failure_"+h.failure] = 1
	}
}
