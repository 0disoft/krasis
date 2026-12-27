package residentagent

import (
	"context"
	"os"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
)

func (o *Operations) updatePeer(fingerprint string) (truststore.PeerRecord, bool) {
	if o.trust == nil {
		return truststore.PeerRecord{}, false
	}
	doc, err := o.trust.List()
	if err != nil {
		return truststore.PeerRecord{}, false
	}
	for _, p := range doc.Peers {
		if p.Fingerprint == fingerprint && p.RevokedAt == nil {
			return p, true
		}
	}
	return truststore.PeerRecord{}, false
}
func (o *Operations) Update(ctx context.Context, r localapi.UpdateRequest) (localapi.UpdateResult, error) {
	result := localapi.UpdateResult{Schema: localapi.UpdateSchema, Code: "rejected"}
	if !r.Valid() || o.updates == nil {
		return result, nil
	}
	if r.Action == "REPORT_DESKTOP" || r.Action == "REPORT_RECOVERY" {
		peer := ""
		if r.Action == "REPORT_RECOVERY" {
			o.mu.Lock()
			if o.sessionState == "CONNECTED" && o.sessionFingerprint == r.Peer {
				peer = r.Peer
			}
			o.mu.Unlock()
		}
		o.updates.ReportDesktopRecovery(*r.Desktop, peer, time.Now())
		result.Code = "ok"
		return result, nil
	}
	if r.Action == "BACKGROUND_STATUS" {
		result.Code = "ok"
		if o.yieldFileTraffic() {
			result.Code = "busy"
		}
		return result, nil
	}
	if r.Action == "STATUS" {
		result.Code = "ok"
		result.Status = projectUpdateStatus(o.updates.Status())
		return result, nil
	}
	p, ok := o.updatePeer(r.Peer)
	if !ok {
		return result, nil
	}
	switch r.Action {
	case "INSPECT_FEATURES":
		report := o.updates.FeatureReport(r.Peer, time.Now())
		result.Features, result.Code = &report, "ok"
		return result, nil
	case "OFFER_NAME":
		if host, err := os.Hostname(); err == nil && p.Role == transport.AuthenticatedPeerConnector && o.updates.OfferName(r.Peer, host, time.Now()) {
			result.Code = "ok"
		}
		return result, nil
	case "READ_NAME":
		if p.Role == transport.AuthenticatedPeerListener {
			result.RecoveryName = o.updates.InspectWorkspace(r.Peer, time.Now()).Capabilities.RecoveryName
			result.Code = "ok"
		}
		return result, nil
	}
	if r.Action == "INSPECT" || r.Action == "INSPECT_CHANNEL" || r.Action == "INSPECT_PROGRESS" {
		var info peerupdate.PeerInspection
		if r.Action == "INSPECT_PROGRESS" {
			info, result.LocalDesktop, result.PeerDesktop, result.Evidence = o.updates.InspectUpdateProgress(r.Peer, time.Now())
		} else {
			info = o.updates.InspectPeer(r.Peer, time.Now())
		}
		// Legacy CLI clients reject extra JSON fields in the update response.
		if r.Action == "INSPECT" {
			info.UpdateChannel = ""
		}
		if r.Action == "INSPECT_PROGRESS" {
			result.LocalWorkspace = o.workspaceRuntime()
			if info.State == "ONLINE" {
				result.PeerWorkspace, _ = o.updates.InspectWorkspaceRuntime(r.Peer, time.Now())
			}

			if info.State != "ONLINE" {
				result.PeerDesktop = nil
			}
			if d := result.LocalDesktop; d != nil && (d.Phase == "WAITING_SAFE_APPLY" || d.Phase == "WAITING_SAFE_RESTART") {
				result.Hold = o.maintenanceHold(r.Peer)
			}
		}
		result.Code, result.PeerInfo = "peer_status", &info
		return result, nil
	}
	if r.Action != "DENY" && r.Action != "APPLY_FAILED" && (o.preflight == nil || o.preflight(p.Alias) != nil) {
		if r.Action == "APPLY" {
			o.updates.RejectReady(r.ID, r.Peer)
			o.mu.Lock()
			o.recordLocked("peer_update_apply_preflight_failed")
			o.mu.Unlock()
			result.Code, result.Status = "apply_preflight_failed", projectUpdateStatus(o.updates.Status())
		}
		return result, nil
	}
	switch r.Action {
	case "APPLY_FAILED":
		o.mu.Lock()
		status := o.updates.Status()
		if o.updateApplying && o.releaseClaim != nil && o.releaseClaimID == "" && status.State == "APPLYING" && status.ID == r.ID && status.Peer == r.Peer {
			o.updates.ApplyFailed()
			o.clearReleaseClaimLocked()
			result.Code = "apply_failed"
		} else if !o.updateApplying && o.updates.RejectReady(r.ID, r.Peer) {
			result.Code = "apply_failed"
		}
		o.mu.Unlock()
	case "ALLOW", "DENY":
		if err := o.updates.Permit(r.Peer, r.Action == "ALLOW"); err != nil {
			return result, nil
		}
		result.Code = "permission_saved"
	case "SEND":
		o.mu.Lock()
		connected := !o.updateApplying && o.root.Err() == nil
		o.mu.Unlock()
		if !connected {
			return result, nil
		}
		if err := o.updates.Prepare(r.Peer, r.Directory); err != nil {
			result.Code = "bundle_failed"
		} else {
			result.Code = "queued"
		}
	case "APPLY":
		o.mu.Lock()
		if o.updateApplying || o.inputSwitch != nil {
			o.recordLocked("peer_update_apply_busy")
			o.mu.Unlock()
			result.Code, result.Status = "apply_busy", projectUpdateStatus(o.updates.Status())
			return result, nil
		}
		if o.root.Err() != nil || (o.sessionDone != nil && o.peerAlias != p.Alias) {
			o.recordLocked("peer_update_apply_session_changed")
			o.updates.RejectReady(r.ID, r.Peer)
			o.mu.Unlock()
			result.Code, result.Status = "apply_session_changed", projectUpdateStatus(o.updates.Status())
			return result, nil
		}
		if !o.updates.HoldFilesForMaintenance() {
			o.mu.Unlock()
			result.Code, result.Status = "apply_busy", projectUpdateStatus(o.updates.Status())
			return result, nil
		}
		directory, revision, err := o.updates.Claim(r.ID, r.Peer)
		if err != nil {
			o.updates.ReleaseFilesForMaintenance()
			o.recordLocked("peer_update_apply_claim_failed")
			o.updates.RejectReady(r.ID, r.Peer)
			o.mu.Unlock()
			result.Code, result.Status = "apply_claim_failed", projectUpdateStatus(o.updates.Status())
			return result, nil
		}
		// Allow the bounded installer/replacement to finish, but never fence
		// local input and management forever after a replacement UI crashes.
		claim := o.beginReleaseClaimLocked(o.updates.Status().Generation, revision, "", 5*time.Minute, func() bool {
			return o.updates.ExpireClaim(r.ID, r.Peer)
		})
		idle := o.sessionDone == nil
		o.mu.Unlock()
		stop := completed("no_active_session")
		if !idle {
			stop, err = o.disconnect(ctx, false)
		}
		ready := err == nil && stop.Status == "COMPLETED"
		if !o.finishPeerUpdatePreparation(claim, ready) {
			result.Code = "apply_claim_failed"
			return result, nil
		}
		if !ready {
			result.Code = "cleanup_failed"
			return result, nil
		}
		// Idle FAULTED is not cleared here. The new GUI must terminate the old
		// process through the verified lifecycle before starting a replacement.
		result.Code = "apply_ready"
		result.Directory = directory
		result.Alias = p.Alias
	}
	result.Status = projectUpdateStatus(o.updates.Status())
	return result, nil
}

func projectUpdateStatus(s peerupdate.Status) localapi.UpdateStatus {
	clip := s.ClipboardTransfer
	return localapi.UpdateStatus{
		ClipboardTransfer: localapi.ClipboardTransferStatus{
			State: clip.State, Format: clip.Format, Direction: clip.Direction,
			Code: clip.Code, Bytes: clip.Bytes, Total: clip.Total,
		},
		ClipboardPeer: s.ClipboardPeer, Diagnostic: s.Diagnostic, ReceivedDiagnostic: s.ReceivedDiagnostic,
		PeerGeneration: s.PeerGeneration, PeerRevision: s.PeerRevision,
		Bytes: s.Bytes, Total: s.Total, State: s.State, Allowed: s.Allowed,
		ID: s.ID, Revision: s.Revision, Generation: s.Generation, Peer: s.Peer,
	}
}

func (o *Operations) finishPeerUpdatePreparation(claim *releaseClaimLifetime, ready bool) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	// Session shutdown runs outside mu. A cancellation or replacement can
	// retire this claim while that wait is in progress. Neither late success
	// nor failure may authorize a launch or clear the newer claim's fence.
	if claim == nil || o.releaseClaim != claim || !o.updateApplying || o.releaseClaimID != "" {
		return false
	}
	if !ready || o.root.Err() != nil {
		o.updates.ApplyFailed()
		o.clearReleaseClaimLocked()
	}
	return o.root.Err() == nil
}

func (o *Operations) updateAuthorized(ctx context.Context, alias, fp string) bool {
	if ctx.Err() != nil {
		return false
	}
	if _, ok := o.updatePeer(fp); !ok {
		return false
	}
	return o.updateManagementAvailable()
}

func (o *Operations) updateManagementAvailable() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.root.Err() == nil && !o.updateApplying
}

// Keep a fresh certificate/trust check on every auxiliary request.
func (o *Operations) runUpdates(ctx context.Context, alias string, prepared productConnection, trust *truststore.Store) {
	if o.updates == nil {
		return
	}
	anchorKey, err := transport.ProductKeyFingerprint(prepared.anchor)
	if err != nil {
		return
	}
	listener := prepared.peer.Role == transport.AuthenticatedPeerConnector
	var resolveListener func() (string, error)
	if listener {
		saved := prepared.profile.Address
		if index := interfaceForAddress(saved); index != 0 {
			resolveListener = func() (string, error) { return resolveInterfaceAddress(saved, index) }
		}
	}
	o.updates.Start(ctx, prepared.profile.Address, prepared.peer.CertificateSHA256, anchorKey, listener, prepared.tls, func() bool {
		profile, err := trust.PeerConnectionWithKeyAnchor(prepared.peer, alias, time.Now())
		return err == nil && profile.Address == prepared.profile.Address && profile.Fingerprint == prepared.profile.Fingerprint &&
			ctx.Err() == nil && o.updateManagementAvailable()
	}, resolveListener)
}
