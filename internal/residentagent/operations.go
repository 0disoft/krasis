package residentagent

import (
	"context"
	"errors"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/agentlifecycle"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/crashguard"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/syncgate"
	"github.com/0disoft/krasis/internal/truststore"
	"github.com/0disoft/krasis/internal/wininput"
)

const DefaultSessionStopTimeout = localapi.DefaultSessionStopTimeout

var (
	ErrNotConfigured = errors.New("resident agent operation is not configured")
	ErrAlreadyActive = errors.New("resident agent session is already active")
)

// SessionRunner must report the shared supervisor's actual state. Starting the
// runner alone is not evidence of a peer connection.
type SessionRunner func(context.Context, string, agent.SupervisorObserver) error

type PairWorkflow interface {
	Handle(context.Context, localapi.OperationRequest) (localapi.OperationResult, error)
}

type trustStore interface {
	List() (truststore.Document, error)
	Revoke(string, time.Time) (truststore.PeerRecord, error)
}

type Operations struct {
	automaticUIStarted atomic.Bool
	motionRelease      atomic.Pointer[localMotionRelease]
	exchangeNonce      [32]byte      // serialized by exchangeBusy; never persisted
	exchangeSession    chan struct{} // session seen at review, guarded by exchangeBusy
	exchangeBusy       atomic.Bool
	positions          atomic.Pointer[positionStats]
	recoveryLoop       *recoveryCycle
	workspaceJobs      map[string]*workspaceJob
	workspaceChanging  bool
	workspaceInputOnly bool
	workspaceIdentity  syncgate.Mutex

	workspacePicker        *destinationPicker
	workspaceDrain         chan struct{}
	workspacePair          bool
	appliedInputs          atomic.Uint64
	inputWait              latencyHistogram
	heartbeatPressure      atomic.Pointer[heartbeatPressure]
	consentMu              sync.Mutex
	localAppData           string
	updates                *peerupdate.Manager
	updateApplying         bool
	updateTargetGeneration int
	updateTargetRevision   string
	releaseClaimID         string
	releaseClaim           *releaseClaimLifetime
	uiReadyAt              time.Time
	uiReadyPID             uint32
	log                    *productlog.Logger
	root                   context.Context
	stopAgent              context.CancelCauseFunc
	identity               productidentity.PublicIdentity
	runner                 SessionRunner
	inputGate              *agentlifecycle.InputGate
	preflight              func(string) error
	switchPreflight        func(string, string) error
	credentials            *productidentity.Store
	pairing                PairWorkflow
	trust                  trustStore
	now                    func() time.Time

	desktopIdle           desktopIdleEvidence
	peerMaintenanceIdle   func(string, time.Time) bool
	maintenanceLeaseIdle  func() bool
	maintenanceLeasePause func(func()) bool

	mu                   sync.Mutex
	sessionStop          context.CancelCauseFunc
	inputSwitch          context.CancelFunc
	switchProgress       *inputSwitchProgress
	switchHold           bool
	sessionTransition    context.CancelCauseFunc
	sessionSourceRefresh *sourceRefreshSlot
	x11LocalSamples      func() uint64
	desktopChanging      bool
	sessionDone          chan struct{}
	guardExitDone        <-chan struct{}
	sessionState         string
	inputBackend         string
	workspaceInput       sessionWorkspaceInput
	boundaryBlocked      string
	boundaryBlockedAt    time.Time
	sessionFaulted       bool
	recoverablePeer      appsettings.Resume
	recoveryHistory      recoveryHistory
	recoveries           []peerRecovery
	linkDown             bool
	listenerStage        string
	sessionOutcome       *sessionOutcome
	peerAlias            string
	sessionFingerprint   string // Exact selected peer for this session; never inferred from a later alias lookup.
	lastStopReason       string
	manualStop           bool
	maintenancePaused    bool
	resumeState          string
	lastCode             string
	counters             map[string]uint64
}

func New(parent context.Context, identity productidentity.PublicIdentity, runner SessionRunner, pairing PairWorkflow, trust trustStore) (*Operations, error) {
	if parent == nil || identity.Fingerprint == "" || identity.Generation == 0 {
		return nil, errors.New("resident agent parent context and device identity are required")
	}
	root, stop := context.WithCancelCause(parent)
	return &Operations{
		root:      root,
		stopAgent: stop,
		identity:  identity,
		runner:    runner,
		pairing:   pairing,
		trust:     trust,
		now:       time.Now,
		lastCode:  "ready",
		counters:  map[string]uint64{},
	}, nil
}

func (operations *Operations) Trust(context.Context) (localapi.Trust, error) {
	result := localapi.Trust{SchemaVersion: localapi.TrustSchemaVersion, Peers: []localapi.TrustedPeer{}}
	if operations.trust == nil {
		return result, nil
	}
	document, err := operations.trust.List()
	if errors.Is(err, truststore.ErrStoreNotFound) {
		return result, nil
	}
	if err != nil {
		return localapi.Trust{}, err
	}
	result.Revision = document.Revision
	for _, peer := range document.Peers {
		result.Peers = append(result.Peers, localapi.TrustedPeer{
			Fingerprint: peer.Fingerprint, Alias: peer.Alias, Role: string(peer.Role),
			AllowInboundControl: peer.AllowInboundControl, Revoked: peer.RevokedAt != nil,
		})
	}
	return result, nil
}

// Change only the incoming input policy of an existing paired device.
// The next connection will request compositor consent if required.
func (operations *Operations) SetInboundControl(ctx context.Context, request localapi.OperationRequest) (localapi.OperationResult, error) {
	operations.mu.Lock()
	defer operations.mu.Unlock()
	if ctx.Err() != nil || operations.root.Err() != nil {
		return rejected("operation_cancelled"), nil
	}
	if request.AllowInboundControl == nil || operations.updateApplying || operations.sessionDone != nil {
		return rejected("active_session_requires_disconnect"), nil
	}
	if pairing, ok := operations.pairing.(interface{ Active() bool }); ok && pairing.Active() {
		return rejected("pairing_already_active"), nil
	}
	store, ok := operations.trust.(interface {
		SetInboundControl(string, bool, time.Time) (truststore.PeerRecord, error)
	})
	if !ok {
		return rejected("not_configured"), nil
	}
	_, err := store.SetInboundControl(request.Fingerprint, *request.AllowInboundControl, operations.now().UTC())
	switch {
	case errors.Is(err, truststore.ErrPeerNotFound), errors.Is(err, truststore.ErrPeerRevoked), errors.Is(err, truststore.ErrStoreNotFound):
		return rejected("peer_not_found"), nil
	case errors.Is(err, truststore.ErrStoreBusy):
		return failed("trust_store_busy"), nil
	case err != nil:
		return localapi.OperationResult{}, err
	default:
		return completed("inbound_control_saved"), nil
	}
}

func (operations *Operations) RevokeTrust(_ context.Context, request localapi.OperationRequest) (localapi.OperationResult, error) {
	operations.mu.Lock()
	defer operations.mu.Unlock()
	if operations.updateApplying {
		return rejected("update_in_progress"), nil
	}
	if operations.trust == nil {
		return rejected("not_configured"), nil
	}
	document, err := operations.trust.List()
	if err != nil {
		if errors.Is(err, truststore.ErrStoreNotFound) {
			return rejected("peer_not_found"), nil
		}
		return localapi.OperationResult{}, err
	}
	alias := ""
	for _, peer := range document.Peers {
		if peer.Fingerprint == request.Fingerprint {
			alias = peer.Alias
			break
		}
	}
	active := operations.sessionDone != nil && operations.peerAlias == alias
	if active {
		return rejected("active_session_requires_disconnect"), nil
	}
	if _, err := operations.trust.Revoke(request.Fingerprint, operations.now().UTC()); err != nil {
		switch {
		case errors.Is(err, truststore.ErrPeerNotFound):
			return rejected("peer_not_found"), nil
		case errors.Is(err, truststore.ErrPeerRevoked):
			return rejected("peer_already_revoked"), nil
		case errors.Is(err, truststore.ErrStoreBusy):
			return failed("trust_store_busy"), nil
		default:
			return localapi.OperationResult{}, err
		}
	}
	operations.recordLocked("trust_revoked")
	return completed("trust_revoked"), nil
}

func (operations *Operations) Topology(ctx context.Context) (localapi.Topology, error) {
	trust, err := operations.Trust(ctx)
	if err != nil {
		return localapi.Topology{}, err
	}
	operations.mu.Lock()
	state, active := operations.stateLocked(), operations.peerAlias
	operations.mu.Unlock()
	result := localapi.Topology{SchemaVersion: localapi.TopologySchemaVersion, State: state, Layout: "UNCONFIGURED", Peers: []localapi.TopologyPeer{}}
	for _, peer := range trust.Peers {
		if peer.Revoked {
			continue
		}
		result.Peers = append(result.Peers, localapi.TopologyPeer{
			Alias: peer.Alias, AllowInboundControl: peer.AllowInboundControl, Connected: peer.Alias == active && state == "CONNECTED",
		})
	}
	sort.Slice(result.Peers, func(left, right int) bool { return result.Peers[left].Alias < result.Peers[right].Alias })
	return result, nil
}

func (operations *Operations) Context() context.Context {
	if operations == nil {
		return nil
	}
	return operations.root
}

func (operations *Operations) Status(context.Context) (localapi.Status, error) {
	operations.mu.Lock()
	defer operations.mu.Unlock()
	return operations.statusLocked(), nil
}

func (operations *Operations) statusLocked() localapi.Status {
	state := operations.stateLocked()
	actions := []string{"PAIR", "SAFE_STOP"}
	if operations.sessionDone != nil {
		actions = []string{"DISCONNECT", "SAFE_STOP"}
	} else if operations.sessionFaulted || operations.inputSwitch != nil {
		actions = []string{"SAFE_STOP"}
	} else {
		actions = append(actions, "CONNECT")
	}
	return localapi.Status{
		SchemaVersion:      localapi.StatusSchemaVersion,
		State:              state,
		ResumeState:        operations.resumeState,
		InputBackend:       operations.inputBackend,
		BoundaryBlocked:    operations.boundaryNoticeLocked(),
		PeerAlias:          operations.peerAlias,
		StopReason:         operations.lastStopReason,
		Actions:            actions,
		DeviceFingerprint:  operations.identity.Fingerprint,
		IdentityGeneration: operations.identity.Generation,
	}
}

func (operations *Operations) Connect(requestContext context.Context, request localapi.OperationRequest) (localapi.OperationResult, error) {
	if requestContext == nil || request.PeerAlias == "" {
		return rejected("invalid_request"), nil
	}
	operations.mu.Lock()
	defer operations.mu.Unlock()
	return operations.connectLocked(requestContext, request)
}

func (operations *Operations) connectLocked(requestContext context.Context, request localapi.OperationRequest) (localapi.OperationResult, error) {
	intent := connectionIntent{request: request}
	if code := operations.admitConnectionLocked(requestContext, &intent); code != "" {
		return rejected(code), nil
	}
	if code := operations.preflightConnectionLocked(requestContext, intent); code != "" {
		return rejected(code), nil
	}
	result := operations.startConnectionLocked(intent.request, nil, nil)
	// A prior safe-stop can outlive the Linux agent. Only a new explicit
	// local connect with a saved target can rearm its packaged watcher.
	_, remote := requestContext.Value(peerConnectPermissionKey{}).(string)
	if runtime.GOOS == "linux" && !remote && !request.AutomaticResume && result.Code == "connect_started" && operations.localAppData != "" {
		paused, err := appsettings.RecoveryPaused(operations.localAppData)
		if err == nil && paused {
			err = appsettings.PauseRecovery(operations.localAppData, false)
		}
		if err != nil {
			operations.recordLocked("recovery_pause_failed")
		}
	}
	return result, nil
}

func (operations *Operations) connectionAdmissionLocked(requestContext context.Context, request localapi.OperationRequest) string {
	if requestContext.Err() != nil || operations.root.Err() != nil {
		return "operation_cancelled"
	}
	if operations.workspacePair || !appsettings.LegacyInputAllowed(operations.localAppData) {
		return "workspace_active"
	}
	return operations.sessionAdmissionLocked(requestContext, request)
}

func (operations *Operations) sessionAdmissionLocked(requestContext context.Context, request localapi.OperationRequest) string {
	_, remote := requestContext.Value(peerConnectPermissionKey{}).(string)
	if (remote || request.AutomaticResume) && operations.lastStopReason == localapi.StopReasonInputPermissionExpired {
		return localapi.StopReasonInputPermissionExpired
	}
	if (remote || request.AutomaticResume) && operations.switchHold {
		return "resume_cancelled"
	}
	if operations.updateApplying {
		return "update_in_progress"
	}
	if operations.sessionFaulted {
		return "session_failed"
	}
	if workflow, ok := operations.pairing.(interface{ Active() bool }); ok && workflow.Active() {
		return "pairing_already_active"
	}
	if operations.runner == nil {
		operations.recordLocked("not_configured")
		return "not_configured"
	}
	return ""
}

func (operations *Operations) checkConnectionLocked(requestContext context.Context, request localapi.OperationRequest, switching bool) string {
	if request.Fingerprint != "" {
		if operations.trust == nil {
			return "selected_peer_changed"
		}
		document, err := operations.trust.List()
		if err != nil {
			return "credential_unavailable"
		}
		matches := 0
		for _, peer := range document.Peers {
			if peer.Alias == request.PeerAlias && peer.RevokedAt == nil {
				matches++
				if peer.Fingerprint != request.Fingerprint {
					return "selected_peer_changed"
				}
			}
		}
		if matches != 1 {
			return "selected_peer_changed"
		}
	}
	var preflightErr error
	if switching && operations.switchPreflight != nil {
		preflightErr = operations.switchPreflight(request.PeerAlias, request.Fingerprint)
	} else if operations.preflight != nil {
		preflightErr = operations.preflight(request.PeerAlias)
	}
	if preflightErr != nil {
		code := "credential_unavailable"
		switch {
		case errors.Is(preflightErr, truststore.ErrConnectionNotConfigured):
			code = "connection_not_configured"
		case errors.Is(preflightErr, truststore.ErrPeerNotFound), errors.Is(preflightErr, truststore.ErrStoreNotFound):
			code = "peer_not_found"
		case errors.Is(preflightErr, truststore.ErrAliasAmbiguous):
			code = "peer_alias_ambiguous"
		}
		operations.recordLocked(code)
		return code
	}
	if requestContext.Err() != nil || operations.root.Err() != nil {
		return "operation_cancelled"
	}
	if fp, remote := requestContext.Value(peerConnectPermissionKey{}).(string); remote {
		// An inbound request can outlive the desktop that saved a stop.
		if !request.AutomaticResume && operations.localAppData != "" {
			saved, err := appsettings.LoadResume(operations.localAppData)
			paused, pauseErr := appsettings.RecoveryPaused(operations.localAppData)
			if err != nil || pauseErr != nil || saved.ManualStop || paused {
				return "resume_cancelled"
			}
		}
		p, ok := operations.updatePeer(fp)
		if !ok || !p.AllowInboundControl || fp != request.Fingerprint || p.Alias != request.PeerAlias {
			return "selected_peer_changed"
		}
	}
	return ""
}

func (operations *Operations) startConnectionLocked(request localapi.OperationRequest, progress *inputSwitchProgress, boundary *boundarySwitch) localapi.OperationResult {
	return operations.launchSessionLocked(request, progress, boundary, nil)
}

func (operations *Operations) launchSessionLocked(request localapi.OperationRequest, progress *inputSwitchProgress, boundary *boundarySwitch, native nativeWorkspaceFactory) localapi.OperationResult {
	ctx, cancel := context.WithCancelCause(operations.root)
	ctx = localapi.WithPeerFingerprint(ctx, request.Fingerprint)
	done := make(chan struct{})
	outcome := &sessionOutcome{inputSwitch: progress, nativeWorkspace: native != nil}
	operations.switchProgress = progress
	if progress != nil {
		progress.acquiring = time.Now()
		progress.set(localapi.SwitchConnecting, "")
	}
	operations.sessionOutcome = outcome
	operations.sessionStop = cancel
	operations.sessionDone = done
	operations.sessionState = "CONNECTING"
	operations.linkDown = false
	operations.listenerStage = ""
	operations.inputBackend = "UNKNOWN"
	operations.workspaceInput = sessionWorkspaceInput{}
	operations.boundaryBlocked, operations.boundaryBlockedAt = "", time.Time{}
	operations.peerAlias = request.PeerAlias
	operations.sessionFingerprint = request.Fingerprint
	operations.lastStopReason = ""
	operations.manualStop = false
	operations.maintenancePaused = false
	operations.switchHold = progress != nil
	operations.recordLocked("connect_started")
	resumeSaved := native != nil || progress != nil || operations.rememberConnectionLocked(request.PeerAlias, request.Fingerprint)
	outcome.savedResume = request.AutomaticResume && native == nil && progress == nil && resumeSaved && operations.resumeState == "SAVED"
	observer := &sessionObserver{native: native, operations: operations, done: done, edgeSwitch: boundary != nil, automaticResume: request.AutomaticResume}
	if boundary != nil {
		observer.gesture = boundary.gesture
	}
	go func(alias string) {
		defer cancel(nil)
		inspect := boundedProtectedInputInspection(wininput.ProtectedInputActive)
		err := operations.runWithProtectedRecovery(ctx, alias, observer, func() bool {
			active, err := inspect(ctx)
			return active || err != nil // An unknown/late observation cannot rearm.
		}, agent.Wait)
		displayChanged := ctx.Err() == nil && displayChangeOnly(err)
		operations.finishSession(done, outcome, err, (ctx.Err() != nil && cancellationOnly(err, context.Cause(ctx))) || peerDisconnectOnly(err, context.Cause(ctx)) || protectedInputOnly(err), displayChanged)
	}(request.PeerAlias)
	if !resumeSaved {
		return completed("connect_started_resume_save_failed")
	}
	return completed("connect_started")
}

func (operations *Operations) Disconnect(ctx context.Context, request localapi.OperationRequest) (localapi.OperationResult, error) {
	if request.IdleMaintenancePeer != "" {
		return operations.idleMaintenancePause(ctx, request.IdleMaintenancePeer)
	}
	return operations.disconnect(ctx, !request.MaintenanceStop)
}

func (operations *Operations) disconnect(ctx context.Context, forget bool) (localapi.OperationResult, error) {
	if ctx == nil {
		return rejected("invalid_request"), nil
	}
	operations.mu.Lock()
	if operations.inputSwitch != nil {
		operations.inputSwitch()
	}
	var resumeErr error
	if forget {
		if operations.recoveryLoop != nil {
			operations.recoveryLoop.cancel()
		}
		resumeErr = operations.forgetConnectionLocked()
		if p := operations.switchProgress; p != nil && p.status.Phase == localapi.SwitchConnecting {
			p.set(localapi.SwitchStopping, localapi.SwitchCancelled)
		} else if p != nil && p.status.Phase == localapi.SwitchLocal {
			operations.switchProgress = nil
		}
	}
	operations.lastStopReason = ""
	operations.manualStop = operations.manualStop || forget
	stop, done := operations.sessionStop, operations.sessionDone
	outcome := operations.sessionOutcome
	if stop == nil || done == nil {
		if forget && operations.recoveryLoop != nil && resumeErr == nil {
			operations.mu.Unlock()
			return completed("disconnected"), nil
		}
		operations.recordLocked("no_active_session")
		operations.mu.Unlock()
		if resumeErr != nil {
			return failed("resume_save_failed"), nil
		}
		return rejected("no_active_session"), nil
	}
	operations.sessionState = "DISCONNECTING"
	operations.log.Event("disconnect_requested")
	stopCause := errLocalDisconnect
	if !forget {
		// Keep the paired supervisor eligible for reconnect after maintenance.
		operations.maintenancePaused = true
		stopCause = errMaintenancePause
	}
	stop(stopCause)
	operations.mu.Unlock()
	return operations.awaitDisconnect(ctx, done, outcome, resumeErr)
}

func (operations *Operations) awaitDisconnect(ctx context.Context, done chan struct{}, outcome *sessionOutcome, resumeErr error) (localapi.OperationResult, error) {
	shutdown, cancel := context.WithTimeout(ctx, DefaultSessionStopTimeout)
	defer cancel()
	select {
	case <-done:
		if outcome != nil && outcome.failed {
			return failed("session_failed"), nil
		}
		operations.mu.Lock()
		operations.recordLocked("disconnected")
		operations.mu.Unlock()
		if resumeErr != nil {
			return failed("resume_save_failed"), nil
		}
		return completed("disconnected"), nil
	case <-shutdown.Done():
		operations.mu.Lock()
		if operations.sessionDone == done {
			operations.sessionFaulted = true
		}
		operations.recordLocked("shutdown_timeout")
		operations.mu.Unlock()
		return failed("shutdown_timeout"), nil
	}
}

func (operations *Operations) Pair(ctx context.Context, request localapi.OperationRequest) (localapi.OperationResult, error) {
	operations.mu.Lock()
	defer operations.mu.Unlock()
	if operations.updateApplying {
		return rejected("update_in_progress"), nil
	}
	if operations.sessionFaulted {
		return rejected("session_failed"), nil
	}
	if operations.sessionDone != nil || operations.inputSwitch != nil {
		return rejected("active_session_requires_disconnect"), nil
	}
	if operations.pairing == nil {
		operations.recordLocked("not_configured")
		return rejected("not_configured"), nil
	}
	return operations.pairing.Handle(ctx, request)
}

func (operations *Operations) Diagnostics(context.Context) (localapi.Diagnostics, error) {
	operations.mu.Lock()
	defer operations.mu.Unlock()
	counters := make(map[string]uint64, len(operations.counters))
	for key, value := range operations.counters {
		counters[key] = value
	}
	operations.recoveryHistory.report(counters)
	if operations.x11LocalSamples != nil {
		counters[x11LocalSamplesCode] = operations.x11LocalSamples()
	}
	if operations.listenerStage != "" && operations.stateLocked() == "RECONNECTING" {
		counters[operations.listenerStage] = 1
	}
	if operations.linkDown && operations.stateLocked() == "RECONNECTING" {
		counters["local_link_down"] = 1
	}
	if operations.sessionFaulted && !operations.manualStop && operations.sessionDone == nil && operations.recoverablePeer.Fingerprint != "" {
		if saved, err := appsettings.LoadResume(operations.localAppData); err == nil && saved == operations.recoverablePeer {
			counters["saved_fault_recoverable"] = 1
		}
	}
	if operations.log.Failed() {
		counters["log_incomplete"] = 1
	}
	return localapi.Diagnostics{
		SchemaVersion: localapi.DiagnosticsSchemaVersion,
		State:         operations.lastCode,
		Counters:      counters,
	}, nil
}

func (operations *Operations) SafeStop(context.Context) (localapi.OperationResult, error) {
	operations.mu.Lock()
	if operations.guardExitPendingLocked() {
		operations.mu.Unlock()
		return rejected("guard_exit_pending"), nil
	}
	if operations.localAppData != "" {
		if err := appsettings.PauseRecovery(operations.localAppData, true); err != nil {
			operations.recordLocked("recovery_pause_failed")
		}
	}
	if operations.inputSwitch != nil {
		operations.inputSwitch()
	}
	operations.recordLocked("safe_stop_requested")
	if operations.sessionDone != nil {
		operations.sessionState = "DISCONNECTING"
	}
	operations.mu.Unlock()
	operations.stopAgent(errors.New("local safe stop requested"))
	return completed("safe_stop_requested"), nil
}

func (operations *Operations) Close(ctx context.Context) error {
	if operations == nil {
		return nil
	}
	operations.stopAgent(context.Canceled)
	operations.mu.Lock()
	if operations.releaseClaim != nil {
		operations.clearReleaseClaimLocked()
	}
	operations.mu.Unlock()
	if workflow, ok := operations.pairing.(interface{ Close(context.Context) error }); ok {
		if err := workflow.Close(ctx); err != nil {
			return err
		}
	}
	result, err := operations.disconnect(ctx, false)
	if err != nil {
		return err
	}
	if result.Code == "no_active_session" || result.Status == "COMPLETED" {
		return nil
	}
	return errors.New(result.Code)
}

func (operations *Operations) finishSession(done chan struct{}, outcome *sessionOutcome, err error, cancelled, displayChanged bool) {
	operations.mu.Lock()
	defer operations.mu.Unlock()
	if operations.sessionDone == done {
		var pending *crashguard.ExitPending
		if errors.As(err, &pending) {
			operations.guardExitDone = pending.Done
		}
	}
	if outcome.switchTimer != nil {
		outcome.switchTimer.Stop()
	}
	displayChanged = displayChanged && outcome.connected && !operations.manualStop && operations.root.Err() == nil
	// This exact error is returned only during portal preparation, after its
	// helpers have exited and before the transport owns any input lease.
	timedOut := err == wininput.ErrWaylandPermissionExpired && (!outcome.connected || outcome.nativeWorkspace)
	permissionExpired := timedOut && !cancelled && !operations.manualStop && operations.root.Err() == nil && operations.sessionState != "DISCONNECTING"
	cancelled = cancelled || displayChanged || timedOut
	outcome.failed = !cancelled || operations.sessionFaulted
	if operations.sessionDone == done {
		if outcome.failed && !cancelled {
			failure := agent.DescribeSessionFailure(err)
			operations.recordSessionFaultLocked(outcome, productlog.FaultCode(failure.Component, failure.Phase, failure.Code))
			if phase := agent.SupervisorExitPhase(err); phase != "" {
				operations.recordSessionFaultLocked(outcome, productlog.FaultCode("supervisor", phase, "failed"))
			}
		}
		operations.sessionStop = nil
		if outcome.recovery != nil {
			outcome.recovery.event.Stopped = true
			operations.finishRecoveryLocked(time.Now())
		}
		operations.sessionDone = nil
		operations.x11LocalSamples = nil
		operations.maintenanceLeaseIdle, operations.maintenanceLeasePause = nil, nil
		operations.sessionOutcome = nil
		operations.sessionState = ""
		operations.inputBackend = "UNKNOWN"
		if permissionExpired && !outcome.failed && operations.sessionFingerprint == "" {
			// An alias-only request has no initial fingerprint. Use the exact
			// peer reported by the runner that prepared the Wayland prompt.
			operations.sessionFingerprint = operations.workspaceInput.peer
		}
		operations.workspaceInput = sessionWorkspaceInput{}
		operations.boundaryBlocked, operations.boundaryBlockedAt = "", time.Time{}
		operations.sessionFaulted = operations.sessionFaulted || outcome.failed
		if permissionExpired && !outcome.failed {
			operations.lastStopReason = localapi.StopReasonInputPermissionExpired
			operations.recordLocked(localapi.StopReasonInputPermissionExpired)
		} else if p := outcome.inputSwitch; p != nil && !outcome.failed &&
			(p.status.Reason == localapi.SwitchConnectionTimeout || p.status.Reason == localapi.SwitchRemotePermissionExpired) {
			operations.lastStopReason = localapi.StopReasonInputSwitchTimeout
			operations.recordLocked(localapi.StopReasonInputSwitchTimeout)
		} else if displayChanged && !outcome.failed {
			operations.lastStopReason = "display_change"
		} else {
			operations.lastStopReason = ""
		}
		if operations.recoverableFaultLocked(outcome, err, cancelled) {
			operations.recoverablePeer = appsettings.Resume{Alias: operations.peerAlias, Fingerprint: operations.sessionFingerprint}
		}
		operations.finishInputSwitchLocked(outcome, permissionExpired)
		if operations.lastStopReason != localapi.StopReasonInputPermissionExpired {
			operations.peerAlias = ""
		}
		if outcome.failed {
			operations.recordLocked("session_failed")
		} else {
			operations.recordLocked("session_stopped")
		}
	}
	// Publish completion only after clearing the session, and wake every waiter.
	close(done)
}

func (operations *Operations) recordLocked(code string) {
	operations.log.Event(code)
	operations.lastCode = code
	operations.counters[code]++
}

func completed(code string) localapi.OperationResult {
	return localapi.OperationResult{SchemaVersion: localapi.ResultSchemaVersion, Status: "COMPLETED", Code: code}
}

func rejected(code string) localapi.OperationResult {
	return localapi.OperationResult{SchemaVersion: localapi.ResultSchemaVersion, Status: "REJECTED", Code: code}
}

func failed(code string) localapi.OperationResult {
	return localapi.OperationResult{SchemaVersion: localapi.ResultSchemaVersion, Status: "FAILED", Code: code}
}
