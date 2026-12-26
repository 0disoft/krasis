package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/cleanupresult"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/wininput"
)

type SourceHook interface {
	RunWithBoundary(context.Context, *wininput.SourceSession, wininput.BoundaryObserver, func()) error
}

type sourceCaptureProvider interface {
	SourceCapture() wininput.SourceActivation
}

type InputBoundaryPort interface {
	application.InputPort
	peer.CursorEntryPort
	peer.ReturnBoundaryPort
	ReturnIntents() <-chan control.ReturnIntent
}

type Connection interface {
	peer.FrameWriter
	peer.SessionConnection
	AuthenticatedPeer() (transport.AuthenticatedPeerContext, error)
}

type Config struct {
	Positions                 *peer.PositionPolicy
	EntryConfirmation         bool
	PointerPercent            int
	Boundary                  control.BoundaryConfig
	EdgeOverlap               control.EdgeOverlap
	QueueCapacity             int
	Now                       peer.ObservationClock
	Liveness                  *LivenessPolicy
	LivenessObserver          peer.LivenessObserver
	SourceObserver            SourceActivityObserver
	PipelineObserver          wininput.SourcePipelineObserver
	QueueObserver             wininput.SourceQueueObserver
	ControlObserver           peer.ControlFlowObserver
	DestinationObserver       application.InputDispositionObserver
	CaptureRecovery           func(bool)
	RecoveryObserver          func(RecoveryReport)
	ActivationFailureObserver func(error)
	TerminationObserver       func(SessionTermination)
	HandoffProfiles           *handoff.Collector
	MaintenanceLease          func(func() bool, func(func()) bool)
	AlternateBoundaries       []AlternateBoundary
	RearmOnStart              bool
	BoundaryContinuation      *wininput.BoundaryContinuation
}

type SourceActivityObserver interface {
	ObserveSourceAction(control.InputAction)
	ObserveBoundaryIntent(control.BoundaryIntent)
}

type Dependencies struct {
	Connection   Connection
	Hook         SourceHook
	Input        InputBoundaryPort
	Effects      application.EffectExecutor
	Authorizer   peer.LeaseAuthorizer
	Management   *SessionRegistry
	TrustRevoker TrustRevoker
}

type Result struct {
	FinalState control.State
	Cause      error
	Recovery   RecoveryReport
}

func RunSession(ctx context.Context, config Config, dependencies Dependencies) (Result, error) {
	if ctx == nil {
		return Result{}, errors.New("agent context is required")
	}
	if err := validate(config, dependencies); err != nil {
		return Result{}, err
	}
	ctx = handoff.WithSession(ctx, config.HandoffProfiles)
	defer handoff.EndSession(ctx)
	if config.HandoffProfiles != nil {
		configureHandoffCorrelation(ctx, dependencies.Connection)
		stopSocketProbe := configureSocketReceiveProbe(ctx, dependencies.Connection)
		defer stopSocketProbe()
		configureGrantReadProgress(ctx, dependencies.Connection)
		configureTCPInfo(ctx, dependencies.Connection)
	}
	connection := newSessionConnectionEvidence(dependencies.Connection, config.ControlObserver)
	authenticatedPeer, err := connection.AuthenticatedPeer()
	if err != nil {
		return Result{}, err
	}
	detector, err := control.NewBoundaryDetector(config.Boundary)
	if err != nil {
		return Result{}, err
	}
	emitter, err := control.NewBoundaryIntentEmitter(detector)
	if err != nil {
		return Result{}, err
	}
	runtime, err := application.NewSessionRuntimeObserved(
		dependencies.Effects,
		dependencies.Input,
		config.DestinationObserver,
	)
	if err != nil {
		return Result{}, err
	}
	coordinator, err := peer.NewSessionWriteCoordinator(connection)
	if err != nil {
		return Result{}, err
	}
	actionSink, err := peer.NewOutboundActionSink(coordinator, runtime, connection)
	if err != nil {
		return Result{}, err
	}
	actionSink.PointerPercent = config.PointerPercent
	var sourceSink wininput.SourceSink = actionSink
	if config.SourceObserver != nil {
		sourceSink = &observedSourceSink{delegate: actionSink, observer: config.SourceObserver}
	}
	observations := wininput.NewSourceObservationRelay(config.PipelineObserver, config.QueueObserver)
	defer observations.Close()
	source, err := wininput.NewSourceSessionWithObservers(config.QueueCapacity, sourceSink, observations.Pipeline(), observations.Queue())
	if err != nil {
		return Result{}, err
	}
	if config.Positions != nil {
		if config.Liveness == nil || config.Positions.Enabled && (!config.EntryConfirmation || !config.Positions.Rect.Valid()) {
			return Result{}, control.ErrInvalidBoundaryConfig
		}
		source.PreserveMotionOrder()
		if config.Positions.Pause != nil {
			source.SetMotionPause(config.Positions.Pause.Gate())
		}
	}
	var boundaryObserver wininput.BoundaryObserver = emitter
	var continuation *continuationBoundary
	if config.RearmOnStart {
		emitter.HoldUntilRearm()
		if gesture := config.BoundaryContinuation; gesture != nil && gesture.Matches(config.Boundary) {
			continuation = &continuationBoundary{emitter: emitter, gesture: gesture, config: config.Boundary, runtime: runtime}
			boundaryObserver = continuation
		}
	}
	var preparationHints chan time.Time
	preparationSupported := false
	if capability, ok := dependencies.Connection.(interface{ SupportsInputPreparation() bool }); ok {
		preparationSupported = capability.SupportsInputPreparation()
	}
	if preparationSupported {
		preparationHints = make(chan time.Time, 1)
		boundaryObserver = &preparationBoundary{next: boundaryObserver, config: config.Boundary, hints: preparationHints, movementAt: time.Now()}
	}
	emergency, err := wininput.NewEmergencyBoundaryObserver(source, boundaryObserver)
	if err != nil {
		return Result{}, err
	}
	var hookBoundary wininput.BoundaryObserver = emergency
	var alternates []*alternateBoundaryObserver
	seen := map[control.ScreenEdge]bool{}
	for _, settings := range config.AlternateBoundaries {
		if seen[settings.Config.Edge] || len(alternates) >= 2 || settings.Portal && len(config.AlternateBoundaries) > 1 {
			return Result{}, control.ErrInvalidBoundaryConfig
		}
		seen[settings.Config.Edge] = true
		alternate, err := newAlternateBoundaryObserver(hookBoundary, config.Boundary, settings)
		if err != nil {
			return Result{}, err
		}
		alternates = append(alternates, alternate)
		hookBoundary = alternate
	}
	var outboundSource peer.SourceActivation = source
	if provider, ok := dependencies.Hook.(sourceCaptureProvider); ok {
		capture := provider.SourceCapture()
		if capture == nil {
			return Result{}, errors.New("source capture provider returned no activation owner")
		}
		outboundSource = &combinedSourceActivation{source: source, capture: capture, observer: config.ControlObserver, failureObserver: config.ActivationFailureObserver, profile: ctx}
	}
	outbound, err := peer.NewOutboundControllerObserved(coordinator, runtime, outboundSource, config.ControlObserver)
	if err != nil {
		return Result{}, err
	}
	outbound.LocalEdge, outbound.EdgeOverlap = config.Boundary.Edge, config.EdgeOverlap
	outbound.Returns = dependencies.Input
	if config.EntryConfirmation {
		outbound.OnRequest = source.BeginEntryMotion
	}
	var admissionGate peer.BoundaryAdmissionGate
	if gate, ok := dependencies.Hook.(peer.BoundaryAdmissionGate); ok {
		admissionGate = gate
	}
	returns, err := peer.NewReturnControllerObserved(coordinator, runtime, dependencies.Input, config.ControlObserver)
	if err != nil {
		return Result{}, err
	}
	if config.Positions != nil {
		outbound.Motion, returns.Motion = config.Positions.Pause, config.Positions.Pause
	}
	orchestrator, err := peer.NewBoundaryOrchestratorObservedWithGate(
		&peer.BidirectionalBoundary{Outbound: outbound, Return: returns},
		peer.NewRandomOutboundIdentity,
		config.ControlObserver,
		admissionGate,
	)
	if err != nil {
		return Result{}, err
	}
	responder := &peer.LeaseResponder{Positions: config.Positions,
		Coordinator: coordinator, Runtime: runtime, Authorizer: dependencies.Authorizer, EdgeOverlap: config.EdgeOverlap,
		Peer: authenticatedPeer, Entry: dependencies.Input, Returns: dependencies.Input, Observer: config.ControlObserver,
	}
	if cursor, ok := dependencies.Hook.(peer.ReturnCursorPresentation); ok {
		returns.Cursor = cursor
		responder.Cursor = cursor
		defer cursor.RestoreReturnCursor()
	}
	if dependencies.Management != nil {
		managed, managedErr := newManagedPeerSession(
			authenticatedPeer,
			runtime,
			coordinator,
			outboundSource,
			connection,
			dependencies.TrustRevoker,
			config.Now,
			dependencies.Input,
		)
		if managedErr != nil {
			return Result{}, managedErr
		}
		registration, registerErr := dependencies.Management.register(managed)
		if registerErr != nil {
			return Result{}, registerErr
		}
		defer registration.Close()
	}

	runContext, cancel := context.WithCancelCause(ctx)
	if config.MaintenanceLease != nil {
		config.MaintenanceLease(func() bool {
			return runContext.Err() == nil && runtime.LeaseWatch().State == control.StateLocal
		}, func(stop func()) bool {
			return runContext.Err() == nil && runtime.PauseIfLocal(func() {
				if runContext.Err() == nil {
					stop()
				}
			})
		})
		defer config.MaintenanceLease(nil, nil)
	}

	defer cancel(context.Canceled)
	var peerTimeout time.Duration
	if config.Liveness != nil {
		peerTimeout = config.Liveness.PeerTimeout
	}
	sourceReady := make(chan struct{})
	hookReady := make(chan struct{})
	components := []component{
		{name: "source-local-return", wait: hookReady, run: func() error {
			return runSourceLocalReturns(runContext, source, outbound)
		}},
		{role: componentSourceSession, name: "source-session", run: func() error {
			return source.RunWithReady(runContext, func() { close(sourceReady) })
		}},
		{role: componentSourceHook, name: "source-hook", wait: sourceReady, run: func() error {
			return runRecoveringSource(runContext, dependencies.Hook, source, hookBoundary, runtime.LeaseWatch, config.CaptureRecovery, func() {
				if continuation != nil {
					continuation.ready.Store(true)
				}
				close(hookReady)
			})
		}},
		{name: "boundary-orchestrator", wait: hookReady, run: func() error {
			if config.SourceObserver != nil {
				return orchestrator.RunWithIntentObserver(runContext, emitter.Intents(), config.SourceObserver.ObserveBoundaryIntent)
			}
			return orchestrator.Run(runContext, emitter.Intents())
		}},
		{name: "return-controller", run: func() error {
			return returns.Run(runContext, dependencies.Input.ReturnIntents())
		}},
		{role: componentPeerSession, name: "peer-session", run: func() error {
			return peer.RunSessionWithLifecycleObserved(runContext, connection, coordinator, runtime, responder, outbound, config.Now, peerTimeout, config.LivenessObserver)
		}},
	}
	for _, alternate := range alternates {
		components = append(components, component{name: "alternate-boundary", wait: hookReady, run: func() error {
			return alternate.run(runContext, runtime, source, admissionGate)
		}})
	}
	if preparationSupported {
		incoming := make(chan time.Time, 1)
		responder.Preparation = func(_ context.Context, _ time.Time) {
			select {
			case incoming <- time.Now():
			default:
			}
		}
		preparer, _ := dependencies.Authorizer.(inputPreparer)
		components = append(components,
			component{name: "preparation-sender", wait: hookReady, run: func() error {
				return runPreparationSender(runContext, preparationHints, runtime, coordinator)
			}},
			component{name: "preparation-receiver", run: func() error {
				return runPreparationReceiver(runContext, incoming, runtime, preparer, authenticatedPeer, true)
			}},
		)
	}
	if retirement, ok := dependencies.Authorizer.(interface {
		RunLeaseRetirement(context.Context, *peer.ReturnController) error
	}); ok {
		components = append(components, component{name: "planned-lease-return", run: func() error {
			return retirement.RunLeaseRetirement(runContext, returns)
		}})
	}
	if config.Liveness != nil {
		policy := *config.Liveness
		components = append(components, component{role: componentLeaseWatchdog, name: "lease-watchdog", run: func() error {
			return runLeaseWatchdog(runContext, runtime.LeaseWatch, policy, func(cause error) {
				source.Retire()
				cancel(cause)
				_ = connection.InterruptLocal(cause)
			}, runtime.ClaimLeaseExpiry)
		}})
		components = append(components, component{role: componentPeerLiveness, name: "peer-liveness", run: func() error {
			return runLiveness(runContext, coordinator, runtime, policy, config.Now, config.LivenessObserver, returns)
		}})
	}

	var workers sync.WaitGroup
	outcomes := make([]error, len(components))
	workers.Add(len(components))
	for index, current := range components {
		current := current
		go func() {
			defer workers.Done()
			if current.wait != nil {
				select {
				case <-current.wait:
				case <-runContext.Done():
					return
				}
			}
			// On Windows the wire reader already has a scheduling hint. Keep
			// ordered dispatch and heartbeat writes at the same priority, once
			// per worker, without changing deadlines or admission order.
			var runErr error
			if current.role == componentPeerSession || current.role == componentPeerLiveness {
				wininput.RunSourceInputTask(func() { runErr = current.run() })
			} else {
				runErr = current.run()
			}
			if runErr == nil && runContext.Err() == nil {
				runErr = fmt.Errorf("%s stopped unexpectedly", current.name)
			}
			if runErr != nil {
				outcomes[index] = &sessionComponentError{component: current.name, cause: runErr}
				if runContext.Err() == nil {
					cancel(outcomes[index])
				}
			}
		}()
	}
	<-runContext.Done()
	if config.TerminationObserver != nil {
		config.TerminationObserver(describeSessionTermination(context.Cause(runContext), true))
	}
	source.Retire()
	joined := make(chan struct{})
	go func() { workers.Wait(); close(joined) }()
	expired := awaitRecovery(joined, 2*wininput.SourceCleanupTimeout, config.RecoveryObserver)
	cause := context.Cause(runContext)
	firstCause := cause
	if expired {
		cause = errors.Join(cause, ErrRecoveryUnverified)
	}
	cause, sourceHookRetired := classifySessionWorkerShutdown(cause, runContext.Err(), components, outcomes, config.TerminationObserver)
	recovery := RecoveryReport{ForwardingStopped: RecoveryConfirmed, WorkersJoined: RecoveryConfirmed, DeadlineExceeded: expired}
	// A timed-out cleanup helper may still own the runtime mutex. Do not try
	// to turn an already-unverified recovery into another unbounded snapshot.
	if errors.Is(cause, ErrRecoveryUnverified) {
		return Result{FinalState: runtime.LeaseWatch().State, Cause: cause, Recovery: recovery}, cause
	}
	snapshot := runtime.Snapshot()
	for index, current := range components {
		if current.role == componentSourceHook && (sourceHookRetired || expectedWorkerCancellation(outcomes[index], runContext.Err())) {
			recovery.NativeOwnersReleased = RecoveryConfirmed
		}
	}
	if snapshot.PressedCount == 0 {
		recovery.PressedLedgerEmpty = RecoveryConfirmed
	}
	result := Result{FinalState: snapshot.Control.State, Cause: cause, Recovery: recovery}
	if snapshot.Control.State != control.StateLocal {
		return result, errors.Join(fmt.Errorf("agent session stopped outside LOCAL: %s", snapshot), cause, ErrRecoveryUnverified)
	}
	if snapshot.PressedCount != 0 {
		return result, errors.Join(cause, ErrRecoveryUnverified)
	}
	return result, recoveredParentCancellation(ctx, firstCause, result, cause)
}

func classifySessionWorkerShutdown(cause, workerErr error, components []component, outcomes []error, observe func(SessionTermination)) (error, bool) {
	sourceHookRetired := false
	// Wait establishes that every slot is final. Cancellation selects the first
	// cause; it must not discard errors produced later by native/input cleanup.
	for index, outcome := range outcomes {
		role := components[index].role
		if outcome != nil && observe != nil {
			observe(describeSessionTermination(outcome, false))
		}
		if role == componentLeaseWatchdog && errors.Is(outcome, cause) {
			continue
		}
		if outcome != nil && !expectedWorkerCancellation(outcome, workerErr) {
			// Completed source cleanup and peer read recovery carry independent
			// evidence. Their different stop causes do not imply cleanup failed.
			if (role == componentSourceSession || role == componentPeerSession || role == componentSourceHook) &&
				cleanupresult.Confirmed(outcome.(*sessionComponentError).cause) {
				cause = errors.Join(cause, outcome)
				if role == componentSourceHook {
					sourceHookRetired = true
				}
				continue
			}
			if role == componentSourceSession &&
				errors.Is(cause, wininput.ErrSourceCaptureLostForeground) &&
				foregroundLossCleanupOnly(outcome, false) {
				// The source worker can report the same verified foreground
				// loss after another component wins cancellation.
				cause = errors.Join(cause, outcome)
				continue
			}
			if role == componentSourceHook &&
				errors.Is(cause, wininput.ErrSourceCaptureLostForeground) &&
				foregroundLossCleanupOnly(outcome, false) {
				// The capture owner exited after foreground loss. Its joined
				// cancellation is expected; keep the cause for reconnect telemetry.
				cause = errors.Join(cause, outcome)
				sourceHookRetired = true
				continue
			}
			if role == componentPeerSession &&
				errors.Is(cause, wininput.ErrSourceCaptureLostForeground) &&
				foregroundLossCleanupOnly(outcome, true) {
				// The read ended because this source closed its own connection.
				// Keep the diagnostic without treating that closure as a second fault.
				cause = errors.Join(cause, outcome)
				continue
			}
			if !errors.Is(cause, outcome) {
				cause = errors.Join(cause, outcome, ErrRecoveryUnverified)
			} else if role == componentSourceHook {
				cause = errors.Join(cause, ErrRecoveryUnverified)
			}
		}
	}
	return cause, sourceHookRetired
}

// A foreground-loss owner exit may contain only its cause and cancellation.
// Its peer read may also contain the local interruption and a closed stream.
// Any unrelated cleanup failure keeps recovery unverified.
func foregroundLossCleanupOnly(err error, peerRead bool) bool {
	seenLoss := false
	seenInterrupt := false
	seenClosed := false
	var check func(error) bool
	check = func(current error) bool {
		if current == nil {
			return true
		}
		if joined, ok := current.(interface{ Unwrap() []error }); ok {
			for _, child := range joined.Unwrap() {
				if !check(child) {
					return false
				}
			}
			return true
		}
		if wrapped, ok := current.(interface{ Unwrap() error }); ok {
			return check(wrapped.Unwrap())
		}
		if current == wininput.ErrSourceCaptureLostForeground {
			seenLoss = true
			return true
		}
		if current == context.Canceled {
			return true
		}
		if !peerRead {
			return false
		}
		switch current {
		case peer.ErrPeerReadAfterLocalInterrupt:
			seenInterrupt = true
			return true
		case peer.ErrSourceSessionInterrupted, transport.ErrInvalidFrame:
			return true
		case io.ErrClosedPipe, net.ErrClosed, io.EOF:
			seenClosed = true
			return true
		default:
			return false
		}
	}
	return check(err) && seenLoss && (!peerRead || seenInterrupt && seenClosed)
}

func expectedWorkerCancellation(err, expected error) bool {
	if err == nil {
		return true
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		children := joined.Unwrap()
		if len(children) == 0 {
			return false
		}
		for _, child := range children {
			if !expectedWorkerCancellation(child, expected) {
				return false
			}
		}
		return true
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		if child := wrapped.Unwrap(); child != nil {
			return expectedWorkerCancellation(child, expected)
		}
	}
	return expected != nil && (err == expected || err == context.Canceled)
}

type combinedSourceActivation struct {
	profile         context.Context
	profileMu       sync.Mutex
	activeProfile   context.Context
	source          wininput.SourceActivation
	capture         wininput.SourceActivation
	observer        peer.ControlFlowObserver
	failureObserver func(error)
}

func (activation *combinedSourceActivation) Activate() error {
	if activation == nil || activation.source == nil || activation.capture == nil {
		return errors.New("combined source activation is not initialized")
	}
	profile := handoff.Current(activation.profile, "source")
	activation.profileMu.Lock()
	activation.activeProfile = profile
	activation.profileMu.Unlock()
	started := time.Now()
	sourceErr := activation.source.Activate()
	handoff.Record(profile, handoff.SourceActivate, time.Since(started))
	if err := sourceErr; err != nil {
		activation.observe(peer.ControlFlowSourceSessionActivationFailed)
		failure := fmt.Errorf("%w: %w", ErrSourceSessionActivation, err)
		if activation.failureObserver != nil {
			activation.failureObserver(failure)
		}
		return failure
	}
	activation.observe(peer.ControlFlowSourceSessionActivationSucceeded)
	activation.observe(peer.ControlFlowCaptureActivationAttempted)
	started = time.Now()
	var captureErr error
	if capture, ok := activation.capture.(wininput.SourceProfiledActivation); ok {
		captureErr = capture.ActivateProfile(profile)
	} else {
		captureErr = activation.capture.Activate()
	}
	handoff.Record(profile, handoff.CaptureActivate, time.Since(started))
	if err := captureErr; err != nil {
		activation.source.Deactivate()
		activation.deactivateCapture(profile)
		activation.observe(peer.ControlFlowCaptureActivationFailed)
		switch {
		case errors.Is(err, wininput.ErrSourceCaptureActivationAPIRejected):
			activation.observe(peer.ControlFlowCaptureActivationAPIRejected)
		case errors.Is(err, wininput.ErrSourceCaptureActivationVerificationLost):
			activation.observe(peer.ControlFlowCaptureActivationVerificationLost)
		default:
			activation.observe(peer.ControlFlowCaptureActivationSetupFailed)
		}
		failure := fmt.Errorf("%w: %w", ErrSourceCaptureActivation, err)
		if activation.failureObserver != nil {
			activation.failureObserver(failure)
		}
		return failure
	}
	activation.observe(peer.ControlFlowCaptureActivationSucceeded)
	return nil
}

func (activation *combinedSourceActivation) observe(event peer.ControlFlowEvent) {
	if activation != nil && activation.observer != nil {
		activation.observer.ObserveControlFlow(event)
	}
}

func (activation *combinedSourceActivation) Deactivate() {
	activation.DeactivateProfile(nil)
}

func (activation *combinedSourceActivation) DeactivateProfile(ctx context.Context) {
	if activation == nil {
		return
	}
	activation.profileMu.Lock()
	profile := activation.activeProfile
	activation.profileMu.Unlock()
	if height := control.EdgeHeightFromContext(ctx); height != 0 {
		if profile == nil {
			profile = context.Background()
		}
		profile = control.WithEdgeHeight(profile, height)
		if control.VerticalReturnFromContext(ctx) {
			profile = control.WithVerticalReturn(profile)
		}
	}
	started := time.Now()
	defer func() { handoff.Record(profile, handoff.SourceDeactivate, time.Since(started)) }()
	if activation.source != nil {
		activation.source.Deactivate()
	}
	if activation.capture != nil {
		activation.deactivateCapture(profile)
	}
}

func (activation *combinedSourceActivation) deactivateCapture(profile context.Context) {
	if capture, ok := activation.capture.(wininput.SourceProfiledDeactivation); ok {
		capture.DeactivateProfile(profile)
	} else {
		activation.capture.Deactivate()
	}
}

func (activation *combinedSourceActivation) Active() bool {
	if activation == nil {
		return false
	}
	if source, ok := activation.source.(interface{ LocalReturnPending() bool }); ok && source.LocalReturnPending() {
		return true // Block another boundary until the exact revoked generation is cleaned.
	}
	return activation.source != nil && activation.source.Active() ||
		activation.capture != nil && activation.capture.Active()
}

type sessionComponentError struct {
	component string
	cause     error
}

func (err *sessionComponentError) Error() string {
	return fmt.Sprintf("%s: %v", err.component, err.cause)
}

func (err *sessionComponentError) Unwrap() error {
	return err.cause
}

func SessionFailureComponent(err error) string {
	var componentErr *sessionComponentError
	if errors.As(err, &componentErr) {
		return componentErr.component
	}
	return "unknown"
}

type observedSourceSink struct {
	delegate wininput.SourceSink
	observer SourceActivityObserver
}

func (sink *observedSourceSink) SendAction(ctx context.Context, action control.InputAction, isCurrent func() bool) error {
	if err := sink.delegate.SendAction(ctx, action, isCurrent); err != nil {
		return err
	}
	sink.observer.ObserveSourceAction(action)
	return nil
}

func (sink *observedSourceSink) MotionPressure() bool {
	p, ok := sink.delegate.(interface{ MotionPressure() bool })
	return ok && p.MotionPressure()
}

func (sink *observedSourceSink) Interrupt(cause error) error {
	return sink.delegate.Interrupt(cause)
}

func (sink *observedSourceSink) Fail(ctx context.Context, cause error) error {
	return sink.delegate.Fail(ctx, cause)
}

type componentRole uint8

const (
	componentSourceSession componentRole = iota + 1
	componentSourceHook
	componentPeerSession
	componentPeerLiveness
	componentLeaseWatchdog
)

type component struct {
	role componentRole
	name string
	wait <-chan struct{}
	run  func() error
}

func validate(config Config, dependencies Dependencies) error {
	if config.QueueCapacity <= 0 {
		return errors.New("source queue capacity must be positive")
	}
	if config.Now == nil {
		return errors.New("observation clock is required")
	}
	if config.Liveness != nil {
		if err := config.Liveness.Validate(); err != nil {
			return err
		}
	}
	if dependencies.Connection == nil || dependencies.Hook == nil || dependencies.Input == nil || dependencies.Effects == nil || dependencies.Authorizer == nil {
		return errors.New("connection, hook, input, effects, and authorizer are required")
	}
	return nil
}

func DefaultConfig(boundary control.BoundaryConfig) Config {
	return Config{Boundary: boundary, QueueCapacity: 4096, Now: time.Now}
}
