package residentagent

import (
	"context"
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
	if o.sessionDone == observer.done && workspaceConnecting(o.stateLocked()) {
		o.workspaceInput = sessionWorkspaceInput{peer: peer, waiting: waiting}
	}
}

func (observer *sessionObserver) ObserveInputCapabilities(peer string, canReceive bool) {
	o := observer.operations
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.sessionDone == observer.done && workspaceConnecting(o.stateLocked()) {
		o.workspaceInput = sessionWorkspaceInput{peer: peer, prepared: true, canReceive: canReceive}
	}
}

func (o *Operations) peerPermissionExpiredLocked(peer string) bool {
	return peer != "" && o.sessionFingerprint == peer && o.stateLocked() == "LOCAL" &&
		o.lastStopReason == localapi.StopReasonInputPermissionExpired
}

func (o *Operations) peerInputState(peer string) string {
	o.mu.Lock()
	input, connection, done := o.workspaceInput, o.stateLocked(), o.sessionDone
	expired := o.peerPermissionExpiredLocked(peer)
	o.mu.Unlock()
	if !expired && (input.peer != peer || (!workspaceConnecting(connection) && connection != "CONNECTED")) {
		return ""
	}
	record, trusted := o.updatePeer(peer)
	if !trusted {
		return ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if expired {
		if o.peerPermissionExpiredLocked(peer) {
			return peerupdate.InputPermissionExpired
		}
		return ""
	}
	if o.sessionDone != done || o.workspaceInput != input {
		return ""
	}
	return input.state(o.stateLocked(), record.AllowInboundControl)
}

func (o *Operations) WorkspaceStatus(ctx context.Context) (localapi.Status, error) {
	return o.workspaceStatus(ctx, false, false, false)
}

func (o *Operations) WorkspaceStatusV2(ctx context.Context) (localapi.Status, error) {
	return o.workspaceStatus(ctx, true, false, false)
}

func (o *Operations) WorkspaceStatusV3(ctx context.Context) (localapi.Status, error) {
	return o.workspaceStatus(ctx, true, true, false)
}

func (o *Operations) WorkspaceStatusV4(ctx context.Context) (localapi.Status, error) {
	return o.workspaceStatus(ctx, true, true, true)
}

func (o *Operations) workspaceStatus(ctx context.Context, features, placement, overlap bool) (localapi.Status, error) {
	trust, err := o.Trust(ctx)
	o.mu.Lock()
	status, input := o.statusLocked(), o.workspaceInput
	o.mu.Unlock()
	if err != nil {
		// Optional display metadata must not make the connection or its stop action unavailable.
		return status, nil
	}
	workspace := &localapi.WorkspaceInput{Peers: make(map[string]localapi.WorkspacePeerInput)}
	now := time.Now()
	for _, peer := range trust.Peers {
		if peer.Revoked {
			continue
		}
		if peer.Fingerprint == input.peer {
			workspace.State = input.state(status.State, peer.AllowInboundControl)
		}
		if o.updates == nil {
			continue
		}
		observed := o.updates.InspectWorkspace(peer.Fingerprint, now)
		v := localapi.WorkspacePeerInput{State: observed.State, Platform: observed.Platform}
		if cap := observed.Capabilities; features && cap != (peerupdate.PeerCapabilities{}) {
			v.Features = &localapi.WorkspacePeerFeatures{Layout: cap.Layout, VerticalLayout: cap.VerticalLayout, ImageClipboard: cap.ImageClipboard,
				DeviceFiles: cap.DeviceFiles, ReleaseUpdates: cap.ReleaseUpdates, ClipboardReady: observed.ClipboardReady, PeerUpdateAllowed: observed.PeerUpdateAllowed}
			if placement {
				v.Features.Placement = cap.Placement
			}
			if overlap {
				v.Features.OverlapAvailable, v.Features.EdgeProfile = cap.OverlapAvailable, cap.EdgeProfile
			}
		}
		if v.State != "" || v.Platform != "" || v.Features != nil {
			workspace.Peers[peer.Fingerprint] = v
		}
	}
	status.WorkspaceInput = workspace
	return status, nil
}
