package residentagent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

type sessionWorkspaceInput struct {
	peer       string
	waiting    bool
	prepared   bool
	canReceive bool
}

func (input sessionWorkspaceInput) state(connection string, inboundAllowed bool) string {
	if workspaceConnecting(connection) && input.waiting {
		return peerupdate.InputWaitingPermission
	}
	if connection != "CONNECTED" || !input.prepared {
		return ""
	}
	if input.canReceive && inboundAllowed {
		return peerupdate.InputSendReceive
	}
	return peerupdate.InputSendOnly
}

func workspaceConnecting(state string) bool {
	return state == "CONNECTING" || state == "RECONNECTING"
}

func (observer *sessionObserver) ObserveInputPermission(peer string, waiting bool) {
	o := observer.operations
	o.mu.Lock()
	defer o.mu.Unlock()
	if observer.currentLocked() && workspaceConnecting(o.stateLocked()) {
		o.workspaceInput = sessionWorkspaceInput{peer: peer, waiting: waiting}
	}
}

func (observer *sessionObserver) ObserveInputCapabilities(peer string, canReceive bool) {
	o := observer.operations
	o.mu.Lock()
	defer o.mu.Unlock()
	if observer.currentLocked() && workspaceConnecting(o.stateLocked()) {
		o.workspaceInput = sessionWorkspaceInput{peer: peer, prepared: true, canReceive: canReceive}
	}
}

func (o *Operations) peerPermissionExpiredLocked(peer string) bool {
	return peer != "" && o.sessionFingerprint == peer && o.stateLocked() == "LOCAL" &&
		o.lastStopReason == localapi.StopReasonInputPermissionExpired
}

func (o *Operations) peerInputObservation(peer string) (string, string) {
	o.mu.Lock()
	input, connection, done := o.workspaceInput, o.stateLocked(), o.sessionDone
	expired := o.peerPermissionExpiredLocked(peer)
	reconnecting := o.reconnectingToLocked(peer)
	o.mu.Unlock()
	if !expired && !reconnecting && (input.peer != peer || (!workspaceConnecting(connection) && connection != "CONNECTED")) {
		return "", ""
	}
	record, trusted := o.updatePeer(peer)
	if !trusted {
		return "", ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if expired {
		if o.peerPermissionExpiredLocked(peer) {
			return peerupdate.InputPermissionExpired, ""
		}
		return "", ""
	}
	if o.sessionDone != done || o.workspaceInput != input {
		return "", ""
	}
	if reconnecting && record.Alias == o.peerAlias && o.reconnectingToLocked(peer) {
		// One opaque identifier per uninterrupted retry episode, scoped to
		// the selected authenticated peer. Ordinary backoff never rotates it.
		var id string
		if outcome := o.sessionOutcome; outcome != nil {
			if outcome.retrySession == "" {
				var token [16]byte
				rand.Read(token[:])
				outcome.retrySession = hex.EncodeToString(token[:])
			}
			id = outcome.retrySession
		}
		return peerupdate.InputReconnecting, id
	}
	return input.state(o.stateLocked(), record.AllowInboundControl), ""
}

func (o *Operations) WorkspaceStatus(ctx context.Context) (localapi.Status, error) {
	return o.WorkspaceStatusFor(ctx, 1)
}

func (o *Operations) WorkspaceStatusV2(ctx context.Context) (localapi.Status, error) {
	return o.WorkspaceStatusFor(ctx, 2)
}

func (o *Operations) WorkspaceStatusV3(ctx context.Context) (localapi.Status, error) {
	return o.WorkspaceStatusFor(ctx, 3)
}

func (o *Operations) WorkspaceStatusV4(ctx context.Context) (localapi.Status, error) {
	return o.WorkspaceStatusFor(ctx, 4)
}

func (o *Operations) WorkspaceStatusV5(ctx context.Context) (localapi.Status, error) {
	return o.WorkspaceStatusFor(ctx, 5)
}

func (o *Operations) WorkspaceStatusV6(ctx context.Context) (localapi.Status, error) {
	return o.WorkspaceStatusFor(ctx, 6)
}

func (o *Operations) WorkspaceStatusFor(ctx context.Context, version int) (localapi.Status, error) {
	return o.workspaceStatusForPeer(ctx, version, "")
}

// A selected peer is included even without observations, so the local
// diagnostic can distinguish an unseen peer from a revoked pairing.
func (o *Operations) workspaceStatusForPeer(ctx context.Context, version int, selected string) (localapi.Status, error) {
	projection, ok := localapi.WorkspaceProjectionFor(version)
	if !ok {
		return localapi.Status{}, localapi.ErrProtocol
	}
	trust, err := o.Trust(ctx)
	o.mu.Lock()
	status, input, sessionPeer := o.statusLocked(), o.workspaceInput, o.sessionFingerprint
	hasSession := o.sessionDone != nil
	if projection.CapturePhase && status.State == "CONNECTED" {
		status.CapturePhase = o.heartbeatPressure.Load().phase(time.Now())
		if st := o.positions.Load(); st != nil {
			if st.paused.Load() {
				status.CapturePhase = "MOTION_PAUSED"
			} else if time.Now().UnixNano() < st.droppedUntil.Load() {
				status.CapturePhase = "CLICK_CANCELED"
			}
		}
	}
	var progress inputSwitchProgress
	if projection.InputSwitch && o.switchProgress != nil {
		progress = *o.switchProgress
	}
	o.mu.Unlock()
	if progress.status.Target != "" {
		var observation peerupdate.WorkspaceInspection
		if progress.status.Phase == localapi.SwitchConnecting && o.updates != nil {
			observation = o.updates.InspectWorkspace(progress.status.Target, time.Now())
		}
		projected := progress.project(input, observation)
		status.InputSwitch = &projected
	}
	if sessionPeer == "" {
		sessionPeer = input.peer // The runner resolves alias-only legacy requests.
	}
	// A stopped session retains its fingerprint. Only an expired prompt
	// still identifies a peer after returning to LOCAL.
	if projection.ActiveFingerprint && (hasSession || status.StopReason == localapi.StopReasonInputPermissionExpired) {
		status.ActiveFingerprint = sessionPeer
	}
	if err != nil {
		// Optional display metadata must not make the connection or its stop action unavailable.
		return status, nil
	}
	workspace := &localapi.WorkspaceInput{Peers: make(map[string]localapi.WorkspacePeerInput)}
	now := time.Now()
	for _, peer := range trust.Peers {
		if peer.Revoked || selected != "" && peer.Fingerprint != selected {
			continue
		}
		if peer.Fingerprint == input.peer {
			workspace.State = input.state(status.State, peer.AllowInboundControl)
		}
		var observed peerupdate.WorkspaceInspection
		if o.updates != nil {
			observed = o.updates.InspectWorkspace(peer.Fingerprint, now)
		}
		v := localapi.WorkspacePeerInput{State: observed.State, Platform: observed.Platform}
		if projection.Presence {
			v.InputConnected = status.State == "CONNECTED" && sessionPeer == peer.Fingerprint
			v.Online = observed.Online
			if !observed.LastSeen.IsZero() {
				v.LastSeenMillis = observed.LastSeen.UnixMilli()
			}
		}
		if cap := observed.Capabilities; projection.Features && cap != (peerupdate.PeerCapabilities{}) {
			v.Features = &localapi.WorkspacePeerFeatures{Layout: cap.Layout, VerticalLayout: cap.VerticalLayout, ImageClipboard: cap.ImageClipboard,
				DeviceFiles: cap.DeviceFiles, ReleaseUpdates: cap.ReleaseUpdates, ClipboardReady: observed.ClipboardReady, PeerUpdateAllowed: observed.PeerUpdateAllowed}
			if projection.Placement {
				v.Features.Placement = cap.Placement
			}
			if projection.Overlap {
				v.Features.OverlapAvailable, v.Features.EdgeProfile = cap.OverlapAvailable, cap.EdgeProfile
			}
		}
		if selected != "" || v.State != "" || v.Platform != "" || v.Features != nil || v.InputConnected || v.LastSeenMillis != 0 {
			workspace.Peers[peer.Fingerprint] = v
		}
	}
	status.WorkspaceInput = workspace
	return status, nil
}
