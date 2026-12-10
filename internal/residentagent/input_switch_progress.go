package residentagent

import (
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

// Each admitted switch has one identity. The release reservation and the
// replacement runner use the same progress, but the old runner never owns it.
type inputSwitchProgress struct {
	status    localapi.InputSwitchStatus
	acquiring time.Time
}

func (p *inputSwitchProgress) set(phase localapi.InputSwitchPhase, reason localapi.InputSwitchReason) {
	p.status.Phase, p.status.Reason = phase, reason
}

func (p inputSwitchProgress) peerApproval(peer peerupdate.WorkspaceInspection) string {
	if p.acquiring.IsZero() || peer.InputWaitingSince.Before(p.acquiring) {
		return ""
	}
	switch peer.State {
	case peerupdate.InputWaitingPermission, peerupdate.InputPermissionExpired:
		return peer.State
	default:
		return ""
	}
}

func (p inputSwitchProgress) project(input sessionWorkspaceInput, peer peerupdate.WorkspaceInspection) localapi.InputSwitchStatus {
	result := p.status
	if result.Phase != localapi.SwitchConnecting {
		return result
	}
	approval := p.peerApproval(peer)
	switch {
	case input.waiting && input.peer == result.Target:
		result.Phase = localapi.SwitchWaitingLocalPermission
	case approval == peerupdate.InputWaitingPermission:
		result.Phase = localapi.SwitchWaitingPeerPermission
	case approval == peerupdate.InputPermissionExpired:
		result.Phase = localapi.SwitchPeerPermissionExpired
		result.Reason = localapi.SwitchRemotePermissionExpired
	}
	return result
}

func (p *inputSwitchProgress) rejected(code string) {
	reason := localapi.SwitchConnectionUnavailable
	switch code {
	case "operation_cancelled":
		reason = localapi.SwitchCancelled
	case "selected_peer_changed", "peer_not_found", "peer_alias_ambiguous":
		reason = localapi.SwitchTargetChanged
	}
	p.set(localapi.SwitchLocal, reason)
}

// Caller holds o.mu and has verified the runner generation.
func (o *Operations) finishInputSwitchLocked(outcome *sessionOutcome, permissionExpired bool) {
	p := outcome.inputSwitch
	if p == nil || o.switchProgress != p {
		return
	}
	switch {
	case outcome.connected:
		o.switchProgress = nil
	case outcome.failed:
		p.set(localapi.SwitchRecoveryRequired, localapi.SwitchSessionFailed)
	case permissionExpired:
		p.set(localapi.SwitchLocal, localapi.SwitchLocalPermissionExpired)
	case p.status.Reason != "":
		p.set(localapi.SwitchLocal, p.status.Reason)
	default:
		p.set(localapi.SwitchLocal, localapi.SwitchConnectionUnavailable)
	}
}
