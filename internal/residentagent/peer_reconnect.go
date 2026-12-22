package residentagent

import (
	"context"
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
	return peer != "" && peer == fp && o.sessionDone != nil && o.stateLocked() == "RECONNECTING" &&
		!o.manualStop && !o.updateApplying && !o.desktopChanging && !o.workspaceInput.waiting && o.inputSwitch == nil
}

type peerRetryWindow struct {
	peer                     string
	first, last, next, since time.Time
	attempts                 int
}

func (o *Operations) watchPeerReconnect(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	var window peerRetryWindow
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := time.Now()
			window.observe(ctx, o, now, o.updates.ReconnectingPeers(now))
		}
	}
}

// Require separate observations while LOCAL. Let ordinary startup and short
// network interruptions settle before joining a waiting peer.
func (w *peerRetryWindow) observe(ctx context.Context, o *Operations, now time.Time, peers map[string]peerupdate.RetrySignal) {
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
	if seen.Sub(w.first) < 5*time.Second || w.attempts >= 3 || now.Before(w.next) {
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
