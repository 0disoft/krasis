package residentagent

import (
	"time"

	"github.com/0disoft/krasis/internal/localapi"
)

// One event per interruption, not one per backoff. All access is under o.mu.
type peerRecovery struct {
	peer  string
	event localapi.RecoveryEvent
}

func (o *Operations) backoffLocked(reason string, delay time.Duration, now time.Time) {
	s := o.sessionOutcome
	if s == nil || o.sessionFingerprint == "" {
		return
	}
	if s.recovery == nil {
		s.recovery = &peerRecovery{peer: o.sessionFingerprint, event: localapi.RecoveryEvent{Started: now.UnixMilli(), Initial: !s.connected}}
	}
	s.recovery.event.Attempts++
	s.recovery.event.Reason = reason
	s.nextRetry = now.Add(delay)
}

func (o *Operations) finishRecoveryLocked(now time.Time) {
	s := o.sessionOutcome
	if s == nil || s.recovery == nil {
		return
	}
	s.recovery.event.Finished = now.UnixMilli()
	s.recoveredAt = s.recovery.event.Finished
	o.recoveries = append([]peerRecovery{*s.recovery}, o.recoveries[:min(len(o.recoveries), 4)]...)
	s.recovery = nil
	s.nextRetry = time.Time{}
}

func (o *Operations) canRetryLocked(peer string) bool {
	s := o.sessionOutcome
	return peer != "" && peer == o.sessionFingerprint && !o.manualStop && o.stateLocked() == "RECONNECTING" && s != nil && s.recovery != nil && s.recovery.peer == peer && s.retryNetwork != nil && !s.nextRetry.IsZero() && time.Now().Before(s.nextRetry)
}

func (o *Operations) progressLocked(peer string) *localapi.RecoveryProgress {
	p := &localapi.RecoveryProgress{}
	if s := o.sessionOutcome; s != nil && s.recovery != nil && s.recovery.peer == peer && o.stateLocked() == "RECONNECTING" {
		// Project live stages only onto the current event. Keep the original
		// supervisor failure in history and the existing response shape.
		event := s.recovery.event
		switch o.listenerStage {
		case "address_authenticating":
			if s.nextRetry.IsZero() {
				event.Reason = o.listenerStage
			}
		case "address_save_failed", "address_auth_failed", "address_discovery_unavailable", "address_discovery_exhausted":
			event.Reason = o.listenerStage
		}
		p.Events = append(p.Events, event)
		p.Searching = o.listenerStage == "address_discovery_started" && s.nextRetry.IsZero()
		if !s.nextRetry.IsZero() {
			p.Next = s.nextRetry.UnixMilli()
		}
		p.CanRetry = o.canRetryLocked(peer)
	}
	for _, r := range o.recoveries {
		if r.peer == peer {
			if len(p.Events) == 0 && o.sessionOutcome != nil && peer == o.sessionFingerprint && o.stateLocked() == "CONNECTED" && o.sessionOutcome.recoveredAt == r.event.Finished && !r.event.Stopped {
				p.Restored = true
			}
			p.Events = append(p.Events, r.event)
		}
	}
	if len(p.Events) == 0 {
		return nil
	}
	return p
}

func (observer *sessionObserver) addressSaved() {
	o := observer.operations
	o.mu.Lock()
	defer o.mu.Unlock()
	if s := o.sessionOutcome; observer.currentLocked() && s != nil && s.recovery != nil {
		s.recovery.event.Updated = true
	}
}
