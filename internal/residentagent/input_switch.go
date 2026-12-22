package residentagent

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

const (
	inputSwitchAcquireTimeout  = 30 * time.Second
	inputSwitchPermissionPoll  = 5 * time.Second
	inputSwitchPermissionLimit = 5 * time.Minute
)

// SwitchInput is an explicit local action. Reserve the input slot while the old
// supervisor releases it. Auxiliary file and management services remain live.
func (o *Operations) SwitchInput(ctx context.Context, request localapi.OperationRequest) (localapi.OperationResult, error) {
	return o.switchInput(ctx, request, nil)
}

func (o *Operations) switchInput(ctx context.Context, request localapi.OperationRequest, boundary *boundarySwitch) (localapi.OperationResult, error) {
	if ctx == nil || request.PeerAlias == "" || request.Fingerprint == "" || request.AutomaticResume || ctx.Value(peerConnectPermissionKey{}) != nil {
		return rejected("invalid_request"), nil
	}
	o.mu.Lock()
	if o.inputSwitch != nil || o.sessionState == "DISCONNECTING" || o.desktopChanging {
		o.mu.Unlock()
		return rejected("input_switch_busy"), nil
	}
	if p := o.workspacePicker; p != nil && boundary == nil && o.workspaceDrain != nil && !o.workspaceChanging && !o.manualStop && !o.switchHold && !o.sessionFaulted && !o.updateApplying && !o.maintenancePaused && o.root.Err() == nil && o.sessionState == "CONNECTED" {
		done := o.sessionDone
		o.mu.Unlock()
		return o.pickDestination(ctx, p, done, request)
	}
	if code := o.connectionAdmissionLocked(ctx, request); code != "" {
		o.mu.Unlock()
		return rejected(code), nil
	}
	if boundary != nil && (o.sessionDone != boundary.done || (boundary.owner != nil && !boundary.owner.currentLocked()) || o.sessionState != "CONNECTED" ||
		boundary.pause == nil || !o.boundarySwitchTargetCurrent(boundary)) {
		o.mu.Unlock()
		return rejected("input_switch_busy"), nil
	}
	if code := o.checkConnectionLocked(ctx, request, true); code != "" {
		o.mu.Unlock()
		return rejected(code), nil
	}
	if o.sessionDone != nil && o.peerAlias == request.PeerAlias &&
		(o.sessionFingerprint == request.Fingerprint || o.sessionFingerprint == "" && o.workspaceInput.peer == request.Fingerprint) {
		o.mu.Unlock()
		return completed("input_switch_already_selected"), nil
	}
	// Keep existing recovery intent if a native lease is no longer local.
	// Within the lease gate, save the stop before cancelling the old session.
	var saveErr error
	var transfer context.Context
	var cancel context.CancelFunc
	done, outcome := o.sessionDone, o.sessionOutcome
	progress := &inputSwitchProgress{status: localapi.InputSwitchStatus{Target: request.Fingerprint, Phase: localapi.SwitchReleasing}}
	begin := func() {
		saveErr = o.forgetConnectionLocked()
		if saveErr != nil {
			return
		}
		if boundary != nil && boundary.gesture != nil && (boundary.interrupted() || !boundary.gesture.Current()) {
			boundary.gesture = nil
		}
		o.manualStop, o.switchHold = true, true
		o.switchProgress = progress
		if done != nil {
			transfer, cancel = context.WithCancel(ctx)
			o.inputSwitch = cancel
			o.sessionState = "DISCONNECTING"
			o.lastStopReason = ""
			o.recordLocked("input_switch_releasing")
			o.sessionStop(errLocalDisconnect)
		}
	}
	if boundary == nil {
		begin()
	} else if !boundary.pause(begin) {
		o.mu.Unlock()
		return rejected("input_switch_busy"), nil
	}
	if saveErr != nil {
		o.mu.Unlock()
		return failed("resume_save_failed"), nil
	}
	if done == nil {
		result := o.startConnectionLocked(request, progress, boundary)
		o.mu.Unlock()
		return result, nil
	}
	o.mu.Unlock()

	// Losing the requesting UI does not shorten the existing cleanup deadline.
	result, err := o.awaitDisconnect(o.root, done, outcome, nil)
	o.mu.Lock()
	defer o.mu.Unlock()
	defer cancel()
	o.inputSwitch = nil
	if err != nil || result.Status != "COMPLETED" {
		progress.set(localapi.SwitchRecoveryRequired, localapi.SwitchReleaseFailed)
		return result, err
	}
	if o.desktopChanging {
		progress.rejected("operation_cancelled")
		return rejected("input_switch_busy"), nil
	}
	if code := o.connectionAdmissionLocked(transfer, request); code != "" {
		progress.rejected(code)
		return rejected(code), nil
	}
	if boundary != nil && !o.boundarySwitchTargetCurrent(boundary) {
		progress.rejected("selected_peer_changed")
		return rejected("selected_peer_changed"), nil
	}
	if code := o.checkConnectionLocked(transfer, request, true); code != "" {
		progress.rejected(code)
		return rejected(code), nil
	}
	if boundary != nil && boundary.gesture != nil &&
		(!boundary.gesture.Current() || !preparedBoundaryTarget(o.updates.InspectWorkspace(request.Fingerprint, time.Now()), boundary.target)) {
		boundary.gesture = nil
	}
	result = o.startConnectionLocked(request, progress, boundary)
	session := o.sessionDone
	if boundary != nil && o.updates != nil {
		prepared := boundary.gesture != nil
		go func() {
			if prepared {
				_, _ = o.updates.QueuePreparedPeerConnect(request.Fingerprint, session)
			} else {
				_, _ = o.updates.QueuePeerConnectForSession(request.Fingerprint, session)
			}
		}()
	}
	return result, nil
}

// Network acquisition is bounded separately from local permission dialogs. A
// fresh report of a remote permission dialog allows that prompt to finish.
func (o *Operations) checkInputSwitchDeadline(done chan struct{}, peer string, approvalUntil time.Time) {
	now := time.Now()
	var observation peerupdate.WorkspaceInspection
	if o.updates != nil {
		observation = o.updates.InspectWorkspace(peer, now)
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	if o.sessionDone != done || o.sessionOutcome == nil || o.sessionOutcome.inputSwitch == nil ||
		o.sessionOutcome.connected || !workspaceConnecting(o.sessionState) || o.root.Err() != nil {
		return
	}
	outcome := o.sessionOutcome
	progress := outcome.inputSwitch
	approval := progress.peerApproval(observation)
	if now.Before(approvalUntil) && observation.State == peerupdate.InputWaitingPermission {
		outcome.switchTimer = time.AfterFunc(min(inputSwitchPermissionPoll, time.Until(approvalUntil)), func() {
			o.checkInputSwitchDeadline(done, peer, approvalUntil)
		})
		return
	}
	reason := localapi.SwitchConnectionTimeout
	if approval == peerupdate.InputPermissionExpired || approval == peerupdate.InputWaitingPermission {
		reason = localapi.SwitchRemotePermissionExpired
	}
	progress.set(localapi.SwitchStopping, reason)
	o.manualStop = true
	o.sessionState = "DISCONNECTING"
	o.sessionStop(errLocalDisconnect)
}
