package peer

import (
	"context"
	"errors"
	"fmt"
	"runtime/trace"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/transport"
)

type FrameWriter interface {
	WriteFrameContext(context.Context, transport.Frame) error
}

var ErrInboundPendingMismatch = errors.New("control command does not match the prepared inbound lease")

type OutboundActionSink struct {
	PointerPercent int
	motion         pointerRemainder
	Coordinator    *SessionWriteCoordinator
	Runtime        *application.SessionRuntime
	Connection     interface{ Close() error }
}

type localConnectionInterrupter interface {
	InterruptLocal(error) error
}

func NewOutboundActionSink(
	coordinator *SessionWriteCoordinator,
	runtime *application.SessionRuntime,
	connection interface{ Close() error },
) (*OutboundActionSink, error) {
	if coordinator == nil || runtime == nil || connection == nil {
		return nil, errors.New("write coordinator, runtime, and connection are required")
	}
	return &OutboundActionSink{Coordinator: coordinator, Runtime: runtime, Connection: connection}, nil
}

func (sink *OutboundActionSink) Interrupt(cause error) error {
	if sink == nil || sink.Connection == nil {
		return errors.New("outbound action sink is not initialized")
	}
	if interrupter, ok := sink.Connection.(localConnectionInterrupter); ok {
		return interrupter.InterruptLocal(errors.Join(ErrSourceSessionInterrupted, cause))
	}
	return sink.Connection.Close()
}

func (sink *OutboundActionSink) SendAction(ctx context.Context, action control.InputAction, isCurrent func() bool) error {
	if sink == nil || sink.Coordinator == nil || sink.Runtime == nil {
		return errors.New("outbound action sink is not initialized")
	}
	if isCurrent == nil {
		return errors.New("source generation check is required")
	}
	return sendInputAction(ctx, sink.Coordinator, sink.Runtime, action, isCurrent, sink)
}

func (sink *OutboundActionSink) Fail(ctx context.Context, cause error) error {
	if sink == nil || sink.Coordinator == nil || sink.Runtime == nil {
		return errors.New("outbound action sink is not initialized")
	}
	return failRuntimeCoordinated(ctx, sink.Coordinator, sink.Runtime, cause, nil)
}

func BeginOutboundSession(
	ctx context.Context,
	coordinator *SessionWriteCoordinator,
	runtime *application.SessionRuntime,
	sessionID string,
	epoch string,
	edge control.ScreenEdge,
) error {
	return BeginOutboundSessionObserved(ctx, coordinator, runtime, sessionID, epoch, edge, nil)
}

func BeginOutboundSessionObserved(
	ctx context.Context,
	coordinator *SessionWriteCoordinator,
	runtime *application.SessionRuntime,
	sessionID string,
	epoch string,
	edge control.ScreenEdge,
	observer ControlFlowObserver,
) error {
	if coordinator == nil || runtime == nil {
		return errors.New("write coordinator and runtime are required")
	}
	queued := time.Now()
	return coordinator.Execute(ctx, func(writer FrameWriter) error {
		return beginOutboundSessionAcquired(ctx, writer, runtime, sessionID, epoch, edge, observer, queued)
	})
}

func beginOutboundSessionAcquired(
	ctx context.Context,
	writer FrameWriter,
	runtime *application.SessionRuntime,
	sessionID string,
	epoch string,
	edge control.ScreenEdge,
	observer ControlFlowObserver,
	queued time.Time,
) error {
	handoff.Record(ctx, handoff.RequestCoordinator, time.Since(queued))
	if _, err := runtime.BeginOutbound(ctx, sessionID, epoch); err != nil {
		return fmt.Errorf("%w: %w", ErrOutboundBegin, err)
	}
	started := time.Now()
	err := writeControlOrFail(ctx, writer, runtime, transport.ControlCommand{
		Kind:      transport.ControlLeaseRequest,
		SessionID: sessionID,
		Epoch:     epoch,
		Edge:      edge,
		Height:    cursorHeightForWriter(writer, control.EdgeHeightFromContext(ctx)),
	})
	writtenAt := time.Now()
	handoff.Record(ctx, handoff.RequestWrite, writtenAt.Sub(started))
	if err != nil {
		observeControlFlow(observer, ControlFlowRequestWriteOutcomeUnknown)
		return fmt.Errorf("%w: %w", ErrOutboundRequestWrite, err)
	}
	handoff.RequestWritten(ctx, writtenAt)
	observeControlFlow(observer, ControlFlowRequestWriteCompleted)
	return nil
}

func SendInputAction(
	ctx context.Context,
	coordinator *SessionWriteCoordinator,
	runtime *application.SessionRuntime,
	action control.InputAction,
) error {
	return sendInputAction(ctx, coordinator, runtime, action, nil, nil)
}

var ErrStaleSourceAction = control.ErrSourceActionDiscarded

func sendInputAction(
	ctx context.Context,
	coordinator *SessionWriteCoordinator,
	runtime *application.SessionRuntime,
	action control.InputAction,
	isCurrent func() bool,
	sink *OutboundActionSink,
) error {
	if coordinator == nil || runtime == nil {
		return errors.New("write coordinator and runtime are required")
	}
	if err := action.Validate(); err != nil {
		return err
	}
	ctx, complete := handoff.Input(ctx, "source")
	class := orderedWrite
	if action.Kind == control.InputPointerMove {
		class = motionWrite
	}
	queued := time.Now()
	err := coordinator.execute(ctx, class, func(writer FrameWriter) error {
		handoff.Record(ctx, handoff.InputCoordinator, time.Since(queued))
		if isCurrent != nil && !isCurrent() {
			return ErrStaleSourceAction
		}
		// Keep fractional motion inside the generation check and semantic write lock.
		// A subpixel move must not consume a sequence number.
		if sink != nil && sink.PointerPercent != 0 && sink.PointerPercent != 100 {
			snapshot, err := runtime.SnapshotContext(ctx)
			if err != nil {
				return err
			}
			if !snapshot.HasOutboundStream || snapshot.Control.State != control.StateOutboundActive {
				return errors.New("outbound input requires active stream")
			}
			action = sink.motion.scale(action, snapshot.OutboundStream, sink.PointerPercent)
			if action.Kind == control.InputPointerMove && action.DeltaX == 0 && action.DeltaY == 0 {
				return nil
			}
			if action.Kind == control.InputPointerMove && (action.DeltaX < -control.MaxInputDelta || action.DeltaX > control.MaxInputDelta ||
				action.DeltaY < -control.MaxInputDelta || action.DeltaY > control.MaxInputDelta) {
				// Split both axes proportionally under the same coordinator lock.
				first := action
				first.DeltaX /= 2
				first.DeltaY /= 2
				if err := writeInputFrame(ctx, writer, runtime, first); err != nil {
					return err
				}
				action.DeltaX -= first.DeltaX
				action.DeltaY -= first.DeltaY
			}
		}
		return writeInputFrame(ctx, writer, runtime, action)
	})
	// Profile aggregation can wait for the collector. Release the semantic
	// writer first, even on cancellation or a stale generation.
	complete(err)
	return err
}

func writeInputFrame(ctx context.Context, writer FrameWriter, runtime *application.SessionRuntime, action control.InputAction) error {
	envelope, err := runtime.NextOutboundEnvelope(ctx)
	if err != nil {
		return err
	}
	payload, err := transport.EncodeInputPayload(envelope, action)
	if err != nil {
		return failRuntime(ctx, runtime, err)
	}
	started := time.Now()
	err = writer.WriteFrameContext(ctx, transport.Frame{Kind: transport.MessageInput, Payload: payload})
	handoff.Record(ctx, handoff.InputWrite, time.Since(started))
	if err != nil {
		return failRuntime(ctx, runtime, err)
	}
	return nil
}

func SendHeartbeat(
	ctx context.Context,
	coordinator *SessionWriteCoordinator,
	runtime *application.SessionRuntime,
) error {
	if coordinator == nil || runtime == nil {
		return errors.New("write coordinator and runtime are required")
	}
	return coordinator.execute(ctx, heartbeatWrite, func(writer FrameWriter) error {
		snapshot := runtime.Snapshot()
		if snapshot.Control.State != control.StateInboundActive && snapshot.Control.State != control.StateOutboundActive {
			return errors.New("heartbeat requires an active lease")
		}
		payload, err := transport.EncodeHeartbeatPayload(snapshot.Control.SessionID)
		if err != nil {
			return failRuntime(ctx, runtime, err)
		}
		if err := writer.WriteFrameContext(ctx, transport.Frame{Kind: transport.MessageHeartbeat, Payload: payload}); err != nil {
			return failRuntime(ctx, runtime, err)
		}
		return nil
	})
}

type LeaseAuthorizer interface {
	AuthorizeLease(context.Context, transport.AuthenticatedPeerContext, string, string, time.Time) (leaseID string, accepted bool, err error)
}

type CursorEntryPort interface {
	PrepareEntry(context.Context, control.ScreenEdge) error
	CommitEntry()
	RollbackEntry(context.Context) (application.CursorRollbackOutcome, error)
}

// Optional prepared-state validation immediately before committing an entry.
// A failure uses the same rollback path as any other pending lease failure.
type CursorEntryValidator interface{ ValidateEntry(context.Context) error }

type ReturnBoundaryPort interface {
	ArmReturn(control.ReturnIntent, control.ScreenEdge) error
	RearmReturn(control.ReturnIntent)
	DisarmReturn(control.ReturnIntent)
}

type LeaseResponder struct {
	Positions   *PositionPolicy
	EdgeOverlap control.EdgeOverlap
	Preparation func(context.Context, time.Time)
	Cursor      ReturnCursorPresentation
	Coordinator *SessionWriteCoordinator
	Runtime     *application.SessionRuntime
	Authorizer  LeaseAuthorizer
	Peer        transport.AuthenticatedPeerContext
	Entry       CursorEntryPort
	Returns     ReturnBoundaryPort
	Observer    ControlFlowObserver
	pending     *pendingInboundLease
}

func (responder *LeaseResponder) HandleInputPreparation(ctx context.Context, now time.Time) {
	if responder != nil && responder.Preparation != nil && ctx != nil && ctx.Err() == nil {
		responder.Preparation(ctx, now)
	}
}

type pendingInboundLease struct {
	command      transport.ControlCommand
	returnIntent control.ReturnIntent
}

func (responder *LeaseResponder) HandleLeaseRequest(
	ctx context.Context,
	command transport.ControlCommand,
	observedAt time.Time,
) (resultErr error) {
	if responder == nil || responder.Coordinator == nil || responder.Runtime == nil || responder.Authorizer == nil || responder.Entry == nil || responder.Returns == nil {
		return errors.New("lease responder is not initialized")
	}
	if err := responder.Peer.Validate(); err != nil {
		return err
	}
	if command.Kind != transport.ControlLeaseRequest {
		return errors.New("lease responder requires a lease request")
	}
	height, ok := responder.EdgeOverlap.FromRemote(command.Height)
	if !ok {
		return control.ErrInvalidBoundaryConfig
	}
	requestStarted := time.Now()
	ctx = handoff.Begin(ctx, "receiver", command.SessionID, command.Epoch, requestStarted)
	handoff.RequestReceived(ctx, time.Now())
	rejected := false
	stage := "coordinator"
	defer func() {
		if resultErr != nil {
			resultErr = &LeaseRequestFailure{Stage: stage, Cause: resultErr}
		}
		if resultErr != nil || rejected {
			handoff.Finish(ctx, "error")
		}
	}()
	queued := time.Now()
	observeControlFlow(responder.Observer, ControlFlowRequestReceived)
	return responder.Coordinator.Execute(ctx, func(writer FrameWriter) error {
		handoff.Record(ctx, handoff.RequestCoordinator, time.Since(queued))
		// This view can only reject contention; authorization and PrepareInbound
		// still validate every accepted lease. Never retain the semantic writer
		// behind a native input owner just to discover that its lease is busy.
		if responder.Runtime.LeaseWatch().State != control.StateLocal {
			rejected = true
			// A concurrent outbound request or an existing lease is ordinary
			// contention, not a malformed frame or a broken connection.
			return writeControlOrFail(ctx, writer, responder.Runtime, transport.ControlCommand{
				Kind: transport.ControlLeaseReject, SessionID: command.SessionID, Epoch: command.Epoch,
			})
		}
		handoff.Activate(ctx)
		started := time.Now()
		stage = "authorize"
		authorizeRegion := trace.StartRegion(ctx, "krasis.peer.receiver_authorize")
		leaseID, accepted, err := responder.Authorizer.AuthorizeLease(ctx, responder.Peer, command.SessionID, command.Epoch, observedAt)
		authorizeRegion.End()
		handoff.Record(ctx, handoff.AuthorizeTotal, time.Since(started))
		if err != nil {
			return err
		}
		if !accepted {
			rejected = true
			return writeControlOrFail(ctx, writer, responder.Runtime, transport.ControlCommand{
				Kind:      transport.ControlLeaseReject,
				SessionID: command.SessionID,
				Epoch:     command.Epoch,
			})
		}
		if leaseID == "" {
			return errors.New("accepted lease requires an identifier")
		}
		returnIntent := control.ReturnIntent{SessionID: command.SessionID, Epoch: command.Epoch}
		started = time.Now()
		stage = "return-arm"
		armErr := responder.Returns.ArmReturn(returnIntent, command.Edge)
		handoff.Record(ctx, handoff.ReturnArm, time.Since(started))
		if err := armErr; err != nil {
			return err
		}
		observeControlFlow(responder.Observer, ControlFlowReturnArmSucceeded)
		rollbackEntry := func() (application.CursorRollbackOutcome, error) {
			// Installed DisarmReturn retires cursor access along with the lease.
			// Keep that backend alive for rollback, even after request cancellation.
			defer responder.Returns.DisarmReturn(returnIntent)
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), CleanupTimeout)
			defer cancel()
			observeControlFlow(responder.Observer, ControlFlowEntryRollbackAttempted)
			return responder.Entry.RollbackEntry(cleanupCtx)
		}
		observeControlFlow(responder.Observer, ControlFlowEntryPrepareAttempted)
		if responder.Cursor != nil {
			responder.Cursor.RestoreReturnCursor()
		}
		started = time.Now()
		stage = "entry"
		entryCtx, completeEntry := handoff.Entry(ctx)
		entryErr := responder.Entry.PrepareEntry(control.WithEdgeHeight(entryCtx, height), command.Edge)
		completeEntry(entryErr)
		handoff.Record(ctx, handoff.EntryPrepare, time.Since(started))
		if err := entryErr; err != nil {
			outcome, rollbackErr := rollbackEntry()
			// No grant, stream or remote input exists yet. A known cursor
			// mismatch with completed conditional rollback rejects this request;
			// uncertain placement/cleanup still fails the connection. Never replay.
			if errors.Is(err, application.ErrCursorEntryMismatch) && rollbackErr == nil && ctx.Err() == nil &&
				(outcome == application.CursorRollbackRestored || outcome == application.CursorRollbackNotRestored) {
				rejected = true
				stage = "entry-reject"
				return writeControlOrFail(ctx, writer, responder.Runtime, transport.ControlCommand{
					Kind: transport.ControlLeaseReject, SessionID: command.SessionID, Epoch: command.Epoch,
				})
			}
			return errors.Join(err, rollbackErr)
		}
		observeControlFlow(responder.Observer, ControlFlowEntryPrepared)
		started = time.Now()
		stage = "inbound"
		_, prepareErr := responder.Runtime.PrepareInbound(ctx, command.SessionID, leaseID, command.Epoch)
		handoff.Record(ctx, handoff.PrepareInbound, time.Since(started))
		if err := prepareErr; err != nil {
			_, rollbackErr := rollbackEntry()
			return errors.Join(err, rollbackErr)
		}
		responder.pending = &pendingInboundLease{
			command: transport.ControlCommand{
				Kind: transport.ControlLeaseGrant, SessionID: command.SessionID, LeaseID: leaseID, Epoch: command.Epoch,
			},
			returnIntent: returnIntent,
		}
		stage = "grant"
		payload, err := transport.EncodeControlPayload(transport.ControlCommand{
			Kind:      transport.ControlLeaseGrant,
			SessionID: command.SessionID,
			LeaseID:   leaseID,
			Epoch:     command.Epoch,
		})
		started = time.Now()
		if err == nil {
			grantRegion := trace.StartRegion(ctx, "krasis.peer.grant_write")
			err = writer.WriteFrameContext(ctx, transport.Frame{Kind: transport.MessageControl, Payload: payload})
			grantRegion.End()
		}
		writtenAt := time.Now()
		handoff.Record(ctx, handoff.GrantWrite, writtenAt.Sub(started))
		if err != nil {
			observeControlFlow(responder.Observer, ControlFlowGrantWriteOutcomeUnknown)
			return responder.abortPendingLocked(ctx, fmt.Errorf("%w: %w", ErrInboundGrantWrite, err))
		}
		handoff.GrantWritten(ctx, writtenAt)
		if observer, ok := responder.Observer.(interface{ ObserveInboundGrant(time.Duration) }); ok {
			observer.ObserveInboundGrant(writtenAt.Sub(requestStarted))
		}
		observeControlFlow(responder.Observer, ControlFlowGrantWriteCompleted)
		return nil
	})
}

func (responder *LeaseResponder) HandleLeaseCommit(
	ctx context.Context,
	command transport.ControlCommand,
	observedAt time.Time,
) (resultErr error) {
	if responder == nil || responder.Coordinator == nil || responder.Runtime == nil || responder.Entry == nil || responder.Returns == nil {
		return errors.New("lease responder is not initialized")
	}
	if command.Kind != transport.ControlLeaseCommit {
		return errors.New("lease responder requires a lease commit")
	}
	ctx = handoff.Matching(ctx, "receiver", command.SessionID, command.Epoch)
	defer func() {
		if resultErr != nil {
			handoff.Finish(ctx, "error")
		}
	}()
	queued := time.Now()
	return responder.Coordinator.Execute(ctx, func(FrameWriter) error {
		handoff.Record(ctx, handoff.CommitCoordinator, time.Since(queued))
		started := time.Now()
		defer func() { handoff.Record(ctx, handoff.CommitApply, time.Since(started)) }()
		observeControlFlow(responder.Observer, ControlFlowCommitReceived)
		if !responder.matchesPending(command) {
			return ErrInboundPendingMismatch
		}
		if validator, ok := responder.Entry.(CursorEntryValidator); ok {
			if err := validator.ValidateEntry(ctx); err != nil {
				return responder.abortPendingLocked(ctx, err)
			}
		}
		if _, err := responder.Runtime.CommitInbound(ctx, command.SessionID, command.LeaseID, command.Epoch, observedAt); err != nil {
			return responder.abortPendingLocked(ctx, err)
		}
		responder.Entry.CommitEntry()
		responder.pending = nil
		observeControlFlow(responder.Observer, ControlFlowEntryCommitted)
		return nil
	})
}

func (responder *LeaseResponder) HandleLeaseAbort(
	ctx context.Context,
	command transport.ControlCommand,
) error {
	if responder == nil || responder.Coordinator == nil || responder.Runtime == nil || responder.Entry == nil || responder.Returns == nil {
		return errors.New("lease responder is not initialized")
	}
	if command.Kind != transport.ControlLeaseAbort {
		return errors.New("lease responder requires a lease abort")
	}
	ctx = handoff.Matching(ctx, "receiver", command.SessionID, command.Epoch)
	var emitProfile func()
	err := responder.Coordinator.Execute(ctx, func(FrameWriter) error {
		observeControlFlow(responder.Observer, ControlFlowAbortReceived)
		if !responder.matchesPending(command) {
			return ErrInboundPendingMismatch
		}
		err := responder.abortPendingLocked(ctx, nil)
		emitProfile = handoff.Retire(ctx, "error")
		return err
	})
	if emitProfile != nil {
		emitProfile()
	}
	return err
}

func (responder *LeaseResponder) AbortPending(ctx context.Context) error {
	if responder == nil || responder.Coordinator == nil {
		return errors.New("lease responder is not initialized")
	}
	var emitProfile func()
	err := responder.Coordinator.Execute(ctx, func(FrameWriter) error {
		if pending := responder.pending; pending != nil {
			profile := handoff.Matching(ctx, "receiver", pending.command.SessionID, pending.command.Epoch)
			err := responder.abortPendingLocked(ctx, nil)
			emitProfile = handoff.Retire(profile, "error")
			return err
		}
		return nil
	})
	if emitProfile != nil {
		emitProfile()
	}
	return err
}

func (responder *LeaseResponder) matchesPending(command transport.ControlCommand) bool {
	return responder.pending != nil &&
		responder.pending.command.SessionID == command.SessionID &&
		responder.pending.command.LeaseID == command.LeaseID &&
		responder.pending.command.Epoch == command.Epoch
}

func (responder *LeaseResponder) abortPendingLocked(ctx context.Context, cause error) error {
	if responder.pending == nil {
		return cause
	}
	pending := responder.pending
	responder.pending = nil
	// Runtime release and cursor rollback still need the installed worker.
	// Retirement must run after both, including when either cleanup fails.
	defer responder.Returns.DisarmReturn(pending.returnIntent)
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), CleanupTimeout)
	defer cancel()
	_, runtimeErr := responder.Runtime.AbortInbound(
		cleanupCtx,
		pending.command.SessionID,
		pending.command.LeaseID,
		pending.command.Epoch,
	)
	observeControlFlow(responder.Observer, ControlFlowEntryRollbackAttempted)
	_, rollbackErr := responder.Entry.RollbackEntry(cleanupCtx)
	return errors.Join(cause, runtimeErr, rollbackErr)
}

func writeControlOrFail(
	ctx context.Context,
	writer FrameWriter,
	runtime *application.SessionRuntime,
	command transport.ControlCommand,
) error {
	payload, err := transport.EncodeControlPayload(command)
	if err != nil {
		return failRuntime(ctx, runtime, err)
	}
	if err := writer.WriteFrameContext(ctx, transport.Frame{Kind: transport.MessageControl, Payload: payload}); err != nil {
		return failRuntime(ctx, runtime, err)
	}
	return nil
}

// The network reader can run ahead of OS injection. Only the ordered
// dispatcher may attest the position, after checking the active input stream.
func (r *LeaseResponder) confirmEntry(parent context.Context, f transport.Frame) error {
	ctx, cancel := context.WithTimeout(parent, application.InputInjectionTimeout)
	defer cancel()
	env, reply, e := transport.EntryProbe(f)
	if e != nil {
		return e
	}
	verifier, ok := r.Entry.(interface{ VerifyEntryPosition(context.Context) error })
	if !ok {
		return transport.ErrUnsupportedFrame
	}
	verify := verifier.VerifyEntryPosition
	if transport.IsClickProbe(f) {
		click, ok := r.Entry.(interface{ VerifyClickPosition(context.Context) error })
		if !ok {
			return transport.ErrUnsupportedFrame
		}
		verify = click.VerifyClickPosition
	}
	return r.Coordinator.Execute(ctx, func(w FrameWriter) error {
		snap, e := r.Runtime.SnapshotContext(ctx)
		if e != nil {
			return e
		}
		if !snap.HasStream || snap.Control.State != control.StateInboundActive {
			return transport.ErrInvalidFrame
		}
		if _, e = snap.InputStream.Accept(env); e != nil {
			return e
		}
		if e = verify(ctx); e != nil {
			return e
		}
		return w.WriteFrameContext(ctx, reply)
	})
}
