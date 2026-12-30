package residentagent

import (
	"context"
	"os"
	"runtime"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

// Only the selected peer may see the retry signal. Portal prompts take priority.
func (o *Operations) reconnectingToLocked(peer string) bool {
	fp := o.sessionFingerprint
	if fp == "" {
		fp = o.workspaceInput.peer
	}
	state := o.stateLocked()
	retry := state == "RECONNECTING" || state == "CONNECTING" && o.sessionOutcome != nil && o.sessionOutcome.savedResume
	return peer != "" && peer == fp && o.sessionDone != nil && retry &&
		!o.manualStop && !o.updateApplying && !o.desktopChanging && !o.workspaceInput.waiting && o.inputSwitch == nil
}

type peerRetryWindow struct {
	peer                     string
	first, last, next, since time.Time
	attempts                 int
}

func (o *Operations) watchPeerReconnect(ctx context.Context) {
	// Only the replacement agent receives this scheduling hint. It cannot
	// select or authorize a peer. Read the existing authenticated observations
	// more often during handoff without sending any new network probes.
	var hint string
	if runtime.GOOS == "windows" {
		hint = os.Getenv("KRASIS_UPDATE_RETRY_PEER")
	}
	o.pollPeerReconnect(ctx, hint, o.updates.ReconnectingPeers)
}

func (o *Operations) pollPeerReconnect(ctx context.Context, hint string, signals func(time.Time) map[string]peerupdate.RetrySignal) {
	const normal = 3 * time.Second
	interval := normal
	var until time.Time
	if len(hint) == 64 {
		interval = 250 * time.Millisecond
		until = time.Now().Add(12 * time.Second)
	} else {
		hint = ""
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var window peerRetryWindow
	var faultUIRequested bool
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := time.Now()
			if hint != "" && (!now.Before(until) || window.attempts > 0) {
				ticker.Reset(normal)
				hint = ""
			}
			peers := signals(now)
			if !faultUIRequested && len(peers) > 0 {
				faultUIRequested = o.recoverFaultUI(ctx, now, peers, signals, o.launchPeerUI)
			}
			if hint != "" && window.peer == hint {
				if signal, ok := peers[hint]; ok && signal.Since == window.since && signal.Seen == window.last {
					continue // No new evidence. Avoid rereading settings and trust.
				}
			}
			if hint == "" {
				window.observe(ctx, o, now, peers)
			} else {
				window.observeHandoff(ctx, o, now, peers, hint)
			}
		}
	}
}

// Require separate observations while LOCAL. Let ordinary startup and short
// network interruptions settle before joining a waiting peer.
func (w *peerRetryWindow) observe(ctx context.Context, o *Operations, now time.Time, peers map[string]peerupdate.RetrySignal) {
	w.observeHandoff(ctx, o, now, peers, "")
}

func (w *peerRetryWindow) observeHandoff(ctx context.Context, o *Operations, now time.Time, peers map[string]peerupdate.RetrySignal, hint string) {
	if len(peers) == 0 || o.localAppData == "" || ctx.Err() != nil {
		*w = peerRetryWindow{}
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stateLocked() != "LOCAL" || o.lastStopReason != "" || o.manualStop || o.maintenancePaused || o.desktopChanging || o.inputSwitch != nil || o.switchHold || o.updateApplying || o.guardExitPendingLocked() {
		*w = peerRetryWindow{}
		return
	}
	saved, err := appsettings.LoadResume(o.localAppData)
	signal, ok := peers[saved.Fingerprint]
	seen := signal.Seen
	if err != nil || saved.ManualStop || saved.Alias == "" || saved.Fingerprint == "" || !ok || seen.IsZero() || seen.After(now) || now.Sub(seen) > 6*time.Second {
		*w = peerRetryWindow{}
		return
	}
	// A disabled peer must not spend its budget while waiting for approval.
	record, trusted := o.updatePeer(saved.Fingerprint)
	if !trusted || !record.AllowInboundControl || record.Alias != saved.Alias {
		*w = peerRetryWindow{}
		return
	}
	if w.peer != saved.Fingerprint || signal.Since != w.since || seen.Before(w.last) || seen.Sub(w.last) > 6*time.Second {
		*w = peerRetryWindow{peer: saved.Fingerprint, first: seen, last: seen, since: signal.Since}
		return
	}
	if seen.Equal(w.last) {
		return
	}
	w.last = seen
	// Keep two separate, fresh observations from the same retry episode.
	// Only the first attempt for the exact saved handoff may settle sooner.
	settle := 5 * time.Second
	if hint == saved.Fingerprint && w.attempts == 0 && !signal.Since.IsZero() && !signal.Since.After(w.first) {
		settle = time.Second
	}
	if seen.Sub(w.first) < settle || w.attempts >= 3 || now.Before(w.next) {
		return
	}
	// Use both sets of admission checks: automatic resume honors saved stops,
	// remote admission rechecks inbound permission and the pinned identity.
	ctx = context.WithValue(ctx, peerConnectPermissionKey{}, saved.Fingerprint)
	req := localapi.OperationRequest{PeerAlias: saved.Alias, Fingerprint: saved.Fingerprint, AutomaticResume: true}
	intent := connectionIntent{request: req, saved: saved}
	if o.admitConnectionLocked(ctx, &intent) != "" {
		return
	}
	w.next = now.Add(5 * time.Second << w.attempts)
	w.attempts++
	if o.preflightConnectionLocked(ctx, intent) != "" {
		return
	}
	// A slow preflight may outlive the observation that triggered it.
	if o.updates != nil {
		current := o.updates.ReconnectingPeers(time.Now())[saved.Fingerprint]
		if current.Seen.Before(seen) || current.Since != signal.Since {
			return
		}
	}
	o.startConnectionLocked(intent.request, nil, nil)
}
