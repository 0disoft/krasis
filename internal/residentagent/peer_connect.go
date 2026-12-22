package residentagent

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
)

type peerConnectPermissionKey struct{}

// The caller can only start the connection to its own current paired record.
// Existing sessions to other peers, repair and installation stay outside this capability.
func (o *Operations) connectForPeer(ctx context.Context, fingerprint string) string {
	p, ok := o.updatePeer(fingerprint)
	if !ok || !p.AllowInboundControl || !o.peerConnectAllowed(ctx, fingerprint) {
		return "rejected"
	}
	done, code := o.joinPeerSession(ctx, p.Alias, fingerprint)
	if code != "" {
		return code
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if ctx.Err() != nil {
			return "connection_unconfirmed"
		}
		if !o.peerConnectAllowed(ctx, fingerprint) {
			return "rejected"
		}
		o.mu.Lock()
		state := o.stateLocked()
		current := o.sessionDone == done && o.peerAlias == p.Alias && o.sessionFingerprint == fingerprint
		o.mu.Unlock()
		if !current || ctx.Err() != nil {
			return "connection_unconfirmed"
		}
		switch state {
		case "CONNECTED":
			return "connected"
		case "CONNECTING", "RECONNECTING":
		default:
			return "connection_unconfirmed"
		}
		select {
		case <-ctx.Done():
			return "connection_unconfirmed"
		case <-done:
			return "connection_unconfirmed"
		case <-tick.C:
		}
	}
}

// Pin the runner under the same lock as admission. A concurrent local start
// can be joined, but a later session for the same alias cannot confirm this one.
func (o *Operations) joinPeerSession(ctx context.Context, alias, fingerprint string) (<-chan struct{}, string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.sessionDone != nil {
		switch o.stateLocked() {
		case "CONNECTED", "CONNECTING", "RECONNECTING":
			if o.peerAlias == alias && o.sessionFingerprint == fingerprint {
				return o.sessionDone, ""
			}
		}
		return nil, "busy"
	}
	if o.manualStop || o.maintenancePaused || o.desktopChanging || o.guardExitPendingLocked() {
		return nil, "rejected"
	}
	req := localapi.OperationRequest{PeerAlias: alias, Fingerprint: fingerprint}
	result, err := o.connectLocked(context.WithValue(ctx, peerConnectPermissionKey{}, fingerprint), req)
	if err != nil {
		return nil, "connection_unconfirmed"
	}
	if result.Status != "COMPLETED" {
		return nil, "rejected"
	}
	return o.sessionDone, ""
}

func (o *Operations) peerConnectAllowed(ctx context.Context, fingerprint string) bool {
	p, ok := o.updatePeer(fingerprint)
	return ok && p.AllowInboundControl && o.updateAuthorized(ctx, p.Alias, fingerprint)
}

// peerBoundarySwitchReady advertises current availability only. The receiver
// independently rechecks trust, the active session and desktop admission.
func (o *Operations) peerBoundarySwitchReady(fingerprint string) bool {
	record, trusted := o.updatePeer(fingerprint)
	if !trusted || !record.AllowInboundControl {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.root.Err() == nil && !o.sessionFaulted && !o.updateApplying && !o.desktopChanging &&
		o.sessionDone == nil && o.inputSwitch == nil && o.stateLocked() == "LOCAL" &&
		!o.peerPermissionExpiredLocked(fingerprint)
}
