package productpanel

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
)

// Native startup only. Retrying a read never retries a connection command or
// rewrites settings. The agent arbitrates a manual stop racing this read.
func ResumeAtLogin(ctx context.Context, value BridgeSnapshot, load func() (appsettings.Resume, error), resume func(string, string) BridgeSnapshot) BridgeSnapshot {
	if value.State != "LOCAL" || value.Code != "ok" {
		return value
	}
	var peer appsettings.Resume
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			value.Code = "cancelled"
			return value
		}
		var err error
		peer, err = load()
		if err == nil {
			break
		}
		if errors.Is(err, appsettings.ErrInvalidResume) {
			value.Code = "startup_resume_settings_invalid"
			return value
		}
		if attempt == 2 {
			value.Code = "startup_resume_settings_unavailable"
			return value
		}
		timer := time.NewTimer(time.Duration(attempt+1) * 250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			value.Code = "cancelled"
			return value
		case <-timer.C:
		}
	}
	if peer.ManualStop || peer.Alias == "" {
		return value
	}
	target := resumeTarget{peer.Alias, peer.Fingerprint}
	if _, ok := target.resolve(value.Peers); !ok {
		value.Code = "stale_peer"
		return value
	}
	if ctx.Err() != nil {
		value.Code = "cancelled"
		return value
	}
	value = resume(target.alias, target.fingerprint)
	if resultNeedsObservation(value, target) {
		value.pendingResume = target
	}
	return value
}

// resumeTarget describes an existing pinned trust relationship, not authority
// to connect. DesktopBridge and the agent still recheck at command time.
type resumeTarget struct{ alias, fingerprint string }

func (t resumeTarget) resolve(peers []BridgePeer) (string, bool) {
	var fingerprint string
	matches := 0
	for _, p := range peers {
		if p.Alias == t.alias {
			fingerprint = p.Fingerprint
			matches++
		}
	}
	return fingerprint, matches == 1 && validBridgePeer(t.alias, fingerprint) && (t.fingerprint == "" || t.fingerprint == fingerprint)
}

func resultNeedsObservation(v BridgeSnapshot, t resumeTarget) bool {
	return v.Code == "outcome_unknown" || (v.Code == "ok" && (v.State != "CONNECTED" || v.PeerAlias != t.alias))
}

func (t resumeTarget) permissionExpired(v BridgeSnapshot) bool {
	_, pinned := t.resolve(v.Peers)
	return v.Code == "ok" && v.State == "LOCAL" && v.StopReason == localapi.StopReasonInputPermissionExpired && pinned
}

// observe never dispatches a command. Only a confirmed pinned connection
// resolves an accepted/ambiguous dispatch. A changed peer blocks reuse.
func (t resumeTarget) observe(v BridgeSnapshot) (resolved bool, code string) {
	if v.Code == "ok" || v.Code == "recovery_required" {
		if _, ok := t.resolve(v.Peers); !ok ||
			((v.State == "CONNECTED" || v.State == "CONNECTING" || v.State == "RECONNECTING") && v.PeerAlias != t.alias) {
			return false, "stale_peer"
		}
		if v.State == "CONNECTED" {
			return true, v.Code
		}
		if v.State == "CONNECTING" || v.State == "RECONNECTING" {
			return false, v.Code // Let the supervisor show its own live state.
		}
	}
	return false, "outcome_unknown"
}

// SavedResume serializes Linux package-resume entry points. It survives failed
// handoffs within this process, without writing new state to the settings file.
type SavedResume struct {
	mu      sync.Mutex
	pending resumeTarget
	blocked string
}

func (s *SavedResume) Run(ctx context.Context, bridge *DesktopBridge, load func() (appsettings.Resume, error), accepted func(string)) BridgeSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	value := bridge.Refresh()
	if s.blocked != "" {
		if s.blocked != "ok" {
			value.Code = s.blocked
		}
		return value
	}
	if s.pending.alias != "" {
		if s.pending.permissionExpired(value) {
			s.blocked = "ok" // Display the authoritative permission timeout.
			return value
		}
		resolved, code := s.pending.observe(value)
		value.Code = code
		if resolved {
			s.pending = resumeTarget{}
		} else if code == "stale_peer" {
			s.blocked = "stale_peer"
		}
		return value
	}
	value = ResumeAtLogin(ctx, value, load, func(alias, fp string) BridgeSnapshot {
		out := bridge.resume(ctx, alias, fp)
		if out.Code == "ok" && accepted != nil {
			accepted(fp)
		}
		return out
	})
	s.pending = value.pendingResume
	return value
}

// Explicit actions supersede the process-local observation fence. Serialize
// them with a package resume so a queued automatic command cannot undo them.
func (s *SavedResume) Explicit(action func() BridgeSnapshot) BridgeSnapshot {
	if !s.mu.TryLock() {
		return bridgeFailure("busy")
	}
	defer s.mu.Unlock()
	value := action()
	switch value.Code {
	case "ok":
		s.pending, s.blocked = resumeTarget{}, ""
	case "outcome_unknown":
		s.blocked = "outcome_unknown"
	}
	return value
}
