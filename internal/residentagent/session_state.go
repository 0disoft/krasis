package residentagent

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/agentlifecycle"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/wininput"
)

type sessionOutcome struct {
	savedResume     bool
	readySince      time.Time
	edge            string
	retrySession    string
	dataOnly        bool
	nativeWorkspace bool
	retryNetwork    func()
	recovery        *peerRecovery
	recoveredAt     int64
	nextRetry       time.Time
	failed          bool
	inputSwitch     *inputSwitchProgress
	switchTimer     *time.Timer
	connected       bool
	faultCodes      map[string]bool
}

func displayChangeOnly(err error) bool {
	var transition *agentlifecycle.TransitionError
	if wininput.DualMonitorPreview && errors.As(err, &transition) && transition.Event == agentlifecycle.EventDisplayChange {
		seen, clean := recoveredLifecycleOnly(err, transition)
		return seen && clean
	}
	return errors.Is(err, wininput.ErrDisplayGeometryChanged) && cancellationOnly(err, wininput.ErrDisplayGeometryChanged)
}

func protectedInputOnly(err error) bool {
	return errors.Is(err, wininput.ErrProtectedInput) && cancellationOnly(err, wininput.ErrProtectedInput)
}

// Caller holds operations.mu; the ledger belongs to one runner generation.
func (operations *Operations) recordSessionFaultLocked(outcome *sessionOutcome, code string) {
	if outcome != nil {
		if outcome.faultCodes[code] {
			return
		}
		if outcome.faultCodes == nil {
			outcome.faultCodes = make(map[string]bool)
		}
		outcome.faultCodes[code] = true
	}
	operations.recoveryHistory.failed(code)
	operations.log.Event(code)
	operations.counters[code]++
}

// A requested stop must not hide joined cleanup or deadline failures. The
// supervisor can join the authenticated peer stop with ctx.Err() if a manual
// local stop wins cancellation while the peer's final frame is dispatched.
func peerDisconnectOnly(err, localCause error) bool {
	if !errors.Is(err, peer.ErrPeerDisconnectRequested) {
		return false
	}
	return peerAndLocalStopLeavesOnly(err, localCause == errLocalDisconnect)
}

func peerAndLocalStopLeavesOnly(err error, manualLocalStop bool) bool {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		children := joined.Unwrap()
		if len(children) == 0 {
			return false
		}
		for _, child := range children {
			if !peerAndLocalStopLeavesOnly(child, manualLocalStop) {
				return false
			}
		}
		return true
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		return peerAndLocalStopLeavesOnly(wrapped.Unwrap(), manualLocalStop)
	}
	return err == peer.ErrPeerDisconnectRequested || manualLocalStop && (err == context.Canceled || err == errLocalDisconnect)
}

func cancellationOnly(err, cause error) bool {
	transition, lifecycleStop := cause.(*agentlifecycle.TransitionError)
	if cause == agent.ErrIdleMaintenance || lifecycleStop && transition != nil && transition.Event.Validate() == nil {
		_, clean := recoveredLifecycleOnly(err, cause)
		return clean
	}
	return unprovenCancellationOnly(err, cause)
}

// Proof can be a direct node or a join child, never hidden by an unrelated
// semantic wrapper. Every sibling is checked without generic unwrapping.
func recoveredLifecycleOnly(err, cause error) (seen, clean bool) {
	if agent.RecoveredParentCancellation(err, cause) {
		return true, true
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		clean = len(joined.Unwrap()) > 0
		for _, child := range joined.Unwrap() {
			s, c := recoveredLifecycleOnly(child, cause)
			seen, clean = seen || s, clean && child != nil && c
		}
		return seen, clean
	}
	return false, err == nil || err == cause || err == context.Canceled
}

func unprovenCancellationOnly(err, cause error) bool {
	if err == nil {
		return true
	}
	if agent.RecoveredParentCancellation(err, cause) {
		return false // never rediscover proof through generic unwrap below
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range joined.Unwrap() {
			if !unprovenCancellationOnly(child, cause) {
				return false
			}
		}
		return true
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		if child := wrapped.Unwrap(); child != nil {
			return unprovenCancellationOnly(child, cause)
		}
	}
	return err == cause || err == context.Canceled
}

// Each observer belongs to exactly one runner generation, identified by its
// completion channel. Retained callbacks cannot update a later session.
type sessionObserver struct {
	native          nativeWorkspaceFactory
	automaticResume bool
	operations      *Operations
	done            chan struct{}
	retired         bool
	retrying        bool
	routing         atomic.Bool
	edgeSwitch      bool
	gesture         *wininput.BoundaryContinuation
}

// A protected desktop restart replaces the runner without closing done.
// Check both lifetimes under operations.mu before publishing any callback.
func (observer *sessionObserver) currentLocked() bool {
	return !observer.retired && observer.operations.sessionDone == observer.done
}

const x11LocalSamplesCode = "x11_local_samples"

func (observer *sessionObserver) observeX11LocalSamples(read func() uint64) {
	o := observer.operations
	o.mu.Lock()
	defer o.mu.Unlock()
	if observer.currentLocked() && o.root.Err() == nil {
		o.x11LocalSamples = read
	}
}

func (observer *sessionObserver) observeListener(code string) {
	switch code {
	case "address_listener_bind_failed", "address_listener_ready", "address_listener_rebound", "address_advertisement_unavailable", "address_save_failed", "address_discovery_exhausted", "address_discovery_unavailable", "address_discovery_confirmed", "address_discovery_started", "address_authenticating", "address_auth_failed":
		o := observer.operations
		o.mu.Lock()
		defer o.mu.Unlock()
		if observer.currentLocked() {
			o.listenerStage = code
		}
	}
}

// Link observations explain a wait, never authorize a retry or clear a fault.
func (observer *sessionObserver) observeLink(code string) {
	switch code {
	case "network_link_down", "network_link_unknown", "network_link_usable":
		o := observer.operations
		o.mu.Lock()
		defer o.mu.Unlock()
		if observer.currentLocked() {
			o.linkDown = code == "network_link_down"
		}
	}
}

func (observer *sessionObserver) ObserveInputBackend(protected bool) {
	operations := observer.operations
	operations.mu.Lock()
	defer operations.mu.Unlock()
	if !observer.currentLocked() || operations.root.Err() != nil {
		return
	}
	operations.inputBackend = "PORTABLE"
	if protected {
		operations.inputBackend = "PROTECTED"
	}
}

func (observer *sessionObserver) ObserveSupervisor(snapshot agent.SupervisorSnapshot) {
	operations := observer.operations
	operations.mu.Lock()
	defer operations.mu.Unlock()
	if observer.currentLocked() && snapshot.Recovery != nil && snapshot.Recovery.DeadlineExceeded {
		operations.sessionFaulted = true
		operations.recordSessionFaultLocked(operations.sessionOutcome, productlog.FaultCode("recovery", "deadline", "exceeded"))
		operations.recordLocked("session_failed")
		return
	}
	if !observer.currentLocked() || operations.root.Err() != nil {
		return
	}
	if snapshot.State != "" {
		operations.log.Connection(snapshot.ConnectionID)
		jitter := 0
		if snapshot.BackoffPolicy.Jitter {
			jitter = 20
		}
		operations.log.Retry(productlog.RetrySummary{Policy: "agent-exponential-v1", Unlimited: true, Attempt: snapshot.Attempt, NextMillis: snapshot.RetryAfter.Milliseconds(), InitialMillis: snapshot.BackoffPolicy.Initial.Milliseconds(), MaximumMillis: snapshot.BackoffPolicy.Maximum.Milliseconds(), StableMillis: snapshot.BackoffPolicy.StableAfter.Milliseconds(), StableReset: snapshot.StableReset, JitterPercent: jitter})
	}
	if snapshot.State == agent.SupervisorStopped && snapshot.FailureKind == "session" {
		reason := productlog.FaultCode(snapshot.FailureComponent, snapshot.FailurePhase, snapshot.FailureCode)
		operations.recordSessionFaultLocked(operations.sessionOutcome, reason)
	}
	if operations.sessionState == "DISCONNECTING" {
		return
	}
	var state string
	switch snapshot.State {
	case agent.SupervisorAcquiring:
		switch operations.listenerStage {
		case "address_discovery_started", "address_authenticating", "address_auth_failed", "address_save_failed", "address_discovery_unavailable", "address_discovery_exhausted":
			operations.listenerStage = ""
		}
		if operations.sessionOutcome != nil {
			operations.sessionOutcome.nextRetry = time.Time{}
		}
		if outcome := operations.sessionOutcome; outcome != nil && outcome.inputSwitch != nil && !outcome.connected && outcome.switchTimer == nil {
			peer := operations.sessionFingerprint
			approvalUntil := time.Now().Add(inputSwitchPermissionLimit)
			outcome.switchTimer = time.AfterFunc(inputSwitchAcquireTimeout, func() {
				operations.checkInputSwitchDeadline(observer.done, peer, approvalUntil)
			})
		}
		state = "CONNECTING"
		if observer.retrying {
			state = "RECONNECTING"
		}
	case agent.SupervisorActive:
		if operations.sessionState != "CONNECTED" {
			operations.recoveryHistory.connectedAt = time.Now()
		}
		operations.finishRecoveryLocked(time.Now())
		operations.listenerStage = ""
		state = "CONNECTED"
		if outcome := operations.sessionOutcome; outcome != nil {
			if outcome.inputSwitch != nil && !outcome.connected {
				if outcome.switchTimer != nil {
					outcome.switchTimer.Stop()
				}
				if operations.switchProgress == outcome.inputSwitch {
					outcome.inputSwitch.set(localapi.SwitchConnected, "")
				}
				operations.switchHold = false
				operations.rememberConnectionLocked(operations.peerAlias, operations.sessionFingerprint)
			}
			outcome.connected = true
			outcome.retrySession = ""
		}
	case agent.SupervisorBackoff:
		reason := productlog.ReconnectCode(snapshot.FailureKind, snapshot.FailureComponent, snapshot.FailurePhase, snapshot.FailureCode)
		operations.recoveryHistory.failed(reason)
		operations.backoffLocked(reason, snapshot.RetryAfter, time.Now())
		operations.log.Event(reason)
		operations.counters[reason]++
		if snapshot.PeerTimeoutObserved {
			operations.log.Event("heartbeat_timeout_observed")
			operations.counters["heartbeat_timeout_observed"]++
		}
		if p := operations.switchProgress; p != nil && p.status.Phase == localapi.SwitchConnected {
			operations.switchProgress = nil
		}
		observer.retrying = true
		state = "RECONNECTING"
	case agent.SupervisorStopped:
		if snapshot.FailureKind == "peer_disconnect" {
			operations.recordLocked("peer_disconnect_requested")
		}
		// Completion is published by the runner return, after cleanup, not by
		// this earlier supervisor event.
		state = "DISCONNECTING"
	default:
		return
	}
	if operations.sessionState != state {
		operations.log.Event(state)
	}
	operations.sessionState = state
}

func (operations *Operations) stateLocked() string {
	if operations.sessionFaulted {
		return "FAULTED"
	}
	if operations.sessionDone == nil {
		return "LOCAL"
	}
	if operations.root.Err() != nil {
		return "DISCONNECTING"
	}
	return operations.sessionState
}

func (observer *sessionObserver) setNetworkRetry(wake func()) {
	o := observer.operations
	o.mu.Lock()
	defer o.mu.Unlock()
	if observer.currentLocked() && o.sessionOutcome != nil {
		o.sessionOutcome.retryNetwork = wake
	}
}
