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
	if ctx == nil || request.PeerAlias == "" || request.Fingerprint == "" || request.AutomaticResume || ctx.Value(peerConnectPermissionKey{}) != nil {
		return rejected("invalid_request"), nil
	}
	o.mu.Lock()
	if o.inputSwitch != nil || o.sessionState == "DISCONNECTING" || o.desktopChanging {
		o.mu.Unlock()
		return rejected("input_switch_busy"), nil
	}
	if code := o.connectionAdmissionLocked(ctx, request); code != "" {
		o.mu.Unlock()
		return rejected(code), nil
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
	// Crash recovery and login must not restore the old peer during a switch.
	// Save the newly selected peer only when it actually connects.
	if err := o.forgetConnectionLocked(); err != nil {
		o.mu.Unlock()
		return failed("resume_save_failed"), nil
	}
	o.manualStop, o.switchHold = true, true
	if o.sessionDone == nil {
		result := o.startConnectionLocked(request, true)
		o.mu.Unlock()
		return result, nil
	}
	transfer, cancel := context.WithCancel(ctx)
	o.inputSwitch = cancel
	done, outcome := o.sessionDone, o.sessionOutcome
	o.sessionState = "DISCONNECTING"
	o.lastStopReason = ""
	o.recordLocked("input_switch_releasing")
	o.sessionStop(errLocalDisconnect)
	o.mu.Unlock()

	// Losing the requesting UI does not shorten the existing cleanup deadline.
	result, err := o.awaitDisconnect(o.root, done, outcome, nil)
	o.mu.Lock()
	defer o.mu.Unlock()
	defer cancel()
	o.inputSwitch = nil
	if err != nil || result.Status != "COMPLETED" {
		return result, err
	}
	if o.desktopChanging {
		return rejected("input_switch_busy"), nil
	}
	if code := o.connectionAdmissionLocked(transfer, request); code != "" {
		return rejected(code), nil
	}
	if code := o.checkConnectionLocked(transfer, request, true); code != "" {
		return rejected(code), nil
	}
	return o.startConnectionLocked(request, true), nil
}

// Network acquisition is bounded separately from local permission dialogs. A
// fresh report of a remote permission dialog allows that prompt to finish.
func (o *Operations) checkInputSwitchDeadline(done chan struct{}, peer string, approvalUntil time.Time) {
	now := time.Now()
	waiting := now.Before(approvalUntil) && o.updates != nil &&
		o.updates.InspectWorkspace(peer, now).State == peerupdate.InputWaitingPermission

	o.mu.Lock()
	defer o.mu.Unlock()
	if o.sessionDone != done || o.sessionOutcome == nil || !o.sessionOutcome.switching ||
		o.sessionOutcome.connected || !workspaceConnecting(o.sessionState) || o.root.Err() != nil {
		return
	}
	outcome := o.sessionOutcome
	if waiting {
		outcome.switchTimer = time.AfterFunc(min(inputSwitchPermissionPoll, time.Until(approvalUntil)), func() {
			o.checkInputSwitchDeadline(done, peer, approvalUntil)
		})
		return
	}
	outcome.switchTimedOut = true
	o.manualStop = true
	o.sessionState = "DISCONNECTING"
	o.sessionStop(errLocalDisconnect)
}
