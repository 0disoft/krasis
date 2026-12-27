package productpanel

import (
	"context"
	"encoding/hex"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
)

// UpdateObservation reports what the replacement app can prove. It is not a
// recovery controller: it cannot start an agent, resume a peer or write settings.
const outcomeDisplayWindow = 45 * time.Second

type UpdateObservation struct {
	mu                       sync.Mutex
	historyBase, recorded    string
	revision                 string
	target                   resumeTarget
	known                    bool
	verified                 bool
	deadline                 time.Time
	final, recoveredInstance string
	showUntil                time.Time
}

// TrackHistory is called by the replacement desktop, never by a normal launch.
// A failed history write must not change the actual restart or resume decision.
func (o *UpdateObservation) TrackHistory(base string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if base == "" || o.revision == "" || o.historyBase != "" {
		return
	}
	o.historyBase = base
	_ = appsettings.UpdateRestarted(base, localapi.AgentGeneration, time.Now())
}

func (o *UpdateObservation) remember(state string, now time.Time) {
	if o.historyBase == "" || state == o.recorded {
		return
	}
	// Do not retry a broken history file on every connection refresh.
	o.recorded = state
	_ = appsettings.UpdateResult(o.historyBase, localapi.AgentGeneration, state, o.final != "", now)
}

// Begin uses the launch pin, or the saved connection for package/release
// launches without one. A failed settings read is not proof of no saved peer.
func (o *UpdateObservation) Begin(revision string, launch WorkspaceUpdateLaunch, saved appsettings.Resume, savedErr error, now time.Time) {
	hash, err := hex.DecodeString(revision)
	if err != nil || len(hash) != 20 {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.revision != "" {
		return
	}
	o.revision, o.deadline = revision, now.Add(90*time.Second)
	o.known = launch.Alias != "" || savedErr == nil
	if launch.Alias != "" {
		o.target = resumeTarget{launch.Alias, launch.Fingerprint}
	} else if !saved.ManualStop && savedErr == nil {
		o.target = resumeTarget{saved.Alias, saved.Fingerprint}
	}
}

// Supersede prevents an explicit connect/disconnect from being credited to
// automatic recovery. A completion already observed remains a past result.
func (o *UpdateObservation) Supersede() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.revision != "" && o.final != "RECONNECTED" {
		if o.final == "" {
			o.final = "SUPERSEDED"
			o.remember(o.final, time.Now())
		}
		o.showUntil = time.Time{}
	}
}

func (o *UpdateObservation) Project(ctx context.Context, open func() (Client, error), view BridgeSnapshot, now time.Time) BridgeSnapshot {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.revision == "" {
		return view
	}
	if o.final != "" {
		o.remember(o.final, now)
		// The history remains final. A live success belongs only to the
		// connection that was verified, even during the short banner window.
		if o.final == "RECONNECTED" {
			if !o.matchesConnection(view) || o.recoveredInstance != "" && view.ActiveFingerprint == "" {
				return view
			}
			view.RecoveredInstance = o.recoveredInstance
		}
		if now.Before(o.showUntil) {
			view.UpdateOutcome = o.final
		}
		return view
	}
	// Do not publish a success or permission expiry from a cached status, a
	// retiring agent, or a connection to a different paired identity.
	if !o.verified || view.State == "CONNECTED" || updatePermissionExpiry(o.target, view) != "" {
		if fresh, ok := observedUpdatedAgent(ctx, open, o.revision); ok {
			o.verified = true
			return o.record(view, fresh, now, true)
		}
		if o.verified && view.State == "CONNECTED" {
			view.UpdateOutcome = "OUTCOME_UNKNOWN"
			o.remember(view.UpdateOutcome, now)
			return view
		}
	}
	return o.record(view, view, now, false)
}

func (o *UpdateObservation) matchesConnection(v BridgeSnapshot) bool {
	if v.Code != "ok" || v.State != "CONNECTED" || v.PeerAlias != o.target.alias ||
		v.ActiveFingerprint != "" && v.ActiveFingerprint != o.target.fingerprint {
		return false
	}
	_, pinned := o.target.resolve(v.Peers)
	return pinned
}

func (o *UpdateObservation) record(result, evidence BridgeSnapshot, now time.Time, proven bool) BridgeSnapshot {
	var state, final string
	state, final = o.classify(evidence, now, proven)
	if state == "RECONNECTED" && (!o.matchesConnection(result) || !o.matchesConnection(evidence) ||
		result.ActiveFingerprint != evidence.ActiveFingerprint) {
		result.UpdateOutcome = "RECONNECTING" // Do not contradict the current UI snapshot.
		return result
	}
	if state == "RECONNECTED" && evidence.ActiveFingerprint != "" {
		o.recoveredInstance = evidence.RecoveredInstance
		result.RecoveredInstance = o.recoveredInstance
	}
	result.UpdateOutcome, o.final = state, final
	o.remember(state, now)
	if o.final != "" {
		o.showUntil = now.Add(outcomeDisplayWindow)
	}
	return result
}

func (o *UpdateObservation) classify(view BridgeSnapshot, now time.Time, proven bool) (state, final string) {
	if !o.verified {
		if !now.Before(o.deadline) {
			return "AGENT_UNVERIFIED", ""
		}
		return "VERIFYING_AGENT", ""
	}
	if !o.known {
		return "OUTCOME_UNKNOWN", ""
	}
	if o.target.alias == "" {
		return "NO_SAVED_CONNECTION", "NO_SAVED_CONNECTION"
	}
	if view.Code == "ok" {
		fp, pinned := o.target.resolve(view.Peers)
		// Legacy launches may hydrate the pin only from a complete trust read
		// on the verified build. Subsequent reads must match that fingerprint.
		if pinned && o.target.fingerprint == "" && proven {
			o.target.fingerprint = fp
		}
		pinned = pinned && o.target.fingerprint != ""
		if proven && !pinned {
			return "NOT_RESUMED", "NOT_RESUMED"
		}
		if pinned && proven {
			if expiry := updatePermissionExpiry(o.target, view); expiry != "" {
				return expiry, expiry
			}
		}
		if pinned && view.PeerAlias == o.target.alias {
			switch view.State {
			case "CONNECTED":
				if proven {
					return "RECONNECTED", "RECONNECTED"
				}
			case "CONNECTING", "RECONNECTING":
				if view.InputState == "WAITING_PERMISSION" {
					return "WAITING_PERMISSION_LOCAL", ""
				}
				for _, peer := range view.Peers {
					if peer.Alias == o.target.alias && peer.InputState == "WAITING_PERMISSION" {
						return "WAITING_PERMISSION_PEER", ""
					}
				}
				return "RECONNECTING", ""
			}
		}
		if proven && view.State == "CONNECTED" && view.PeerAlias != o.target.alias {
			return "NOT_RESUMED", "NOT_RESUMED"
		}
	}
	switch view.Code {
	case "stale_peer", "recovery_exhausted", "cancelled":
		return "NOT_RESUMED", "NOT_RESUMED"
	case "outcome_unknown", "agent_incompatible", "recovery_required":
		return "OUTCOME_UNKNOWN", ""
	}
	if !now.Before(o.deadline) {
		return "OUTCOME_UNKNOWN", ""
	}
	return "RECONNECTING", ""
}

func updatePermissionExpiry(target resumeTarget, view BridgeSnapshot) string {
	if view.Code != "ok" || target.alias == "" {
		return ""
	}
	if target.permissionExpired(view) {
		return "PERMISSION_EXPIRED"
	}
	if view.State != "LOCAL" && ((view.State != "CONNECTING" && view.State != "RECONNECTING") || view.PeerAlias != target.alias) {
		return ""
	}
	// A local prompt takes precedence over the peer's previous expiry.
	if view.State != "LOCAL" && view.InputState == "WAITING_PERMISSION" {
		return ""
	}
	if _, ok := target.resolve(view.Peers); ok {
		for _, peer := range view.Peers {
			if peer.Alias == target.alias && peer.InputState == "PERMISSION_EXPIRED" {
				return "PERMISSION_EXPIRED_PEER"
			}
		}
	}
	return ""
}

func observedUpdatedAgent(parent context.Context, open func() (Client, error), revision string) (BridgeSnapshot, bool) {
	if open == nil || parent == nil || parent.Err() != nil {
		return BridgeSnapshot{}, false
	}
	ctx, cancel := context.WithTimeout(parent, 700*time.Millisecond)
	defer cancel()
	client, err := open()
	runtime, ok := client.(interface {
		Runtime(context.Context) (localapi.RuntimeInfo, error)
	})
	if err != nil || !ok {
		return BridgeSnapshot{}, false
	}
	before, err := runtime.Runtime(ctx)
	if err != nil || before.Protocol != localapi.AgentProtocol || before.Generation != localapi.AgentGeneration ||
		before.Build != revision || before.Instance == "" {
		return BridgeSnapshot{}, false
	}
	fresh := NewDesktopBridge(ctx, func() (Client, error) { return client, nil }).Refresh()
	if fresh.Code != "ok" {
		return BridgeSnapshot{}, false
	}
	after, err := runtime.Runtime(ctx)
	fresh.RecoveredInstance = before.Instance
	return fresh, err == nil && ctx.Err() == nil && after == before
}
