package peer

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/cleanupresult"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/transport"
)

type SessionConnection interface {
	ReadFrame() (transport.Frame, error)
	Close() error
}

type ObservationClock func() time.Time

var (
	ErrPeerControlDispatch     = errors.New("peer control frame dispatch failed")
	ErrPeerInputDispatch       = errors.New("peer input frame dispatch failed")
	ErrPeerHeartbeatDispatch   = errors.New("peer heartbeat frame dispatch failed")
	ErrPeerDisconnectRequested = errors.New("peer requested disconnect")
)

func RunSession(
	ctx context.Context,
	connection SessionConnection,
	runtime *application.SessionRuntime,
	requests LeaseRequestHandler,
	now ObservationClock,
) error {
	return runSession(ctx, connection, nil, runtime, requests, nil, now, 0, nil)
}

func RunSessionWithLifecycle(
	ctx context.Context,
	connection SessionConnection,
	coordinator *SessionWriteCoordinator,
	runtime *application.SessionRuntime,
	requests LeaseRequestHandler,
	outbound OutboundLifecycle,
	now ObservationClock,
) error {
	if coordinator == nil {
		return errors.New("lifecycle session write coordinator is required")
	}
	return runSession(ctx, connection, coordinator, runtime, requests, outbound, now, 0, nil)
}

func RunSessionWithLifecycleObserved(
	ctx context.Context,
	connection SessionConnection,
	coordinator *SessionWriteCoordinator,
	runtime *application.SessionRuntime,
	requests LeaseRequestHandler,
	outbound OutboundLifecycle,
	now ObservationClock,
	peerTimeout time.Duration,
	observer LivenessObserver,
) error {
	if coordinator == nil {
		return errors.New("lifecycle session write coordinator is required")
	}
	if peerTimeout < 0 {
		return errors.New("peer timeout cannot be negative")
	}
	return runSession(ctx, connection, coordinator, runtime, requests, outbound, now, peerTimeout, observer)
}

func runSession(
	ctx context.Context,
	connection SessionConnection,
	coordinator *SessionWriteCoordinator,
	runtime *application.SessionRuntime,
	requests LeaseRequestHandler,
	outbound OutboundLifecycle,
	now ObservationClock,
	peerTimeout time.Duration,
	observer LivenessObserver,
) (returnErr error) {
	if connection == nil || runtime == nil || now == nil {
		return errors.New("session connection, runtime, and observation clock are required")
	}
	ownedConnection := &sessionConnectionOwner{SessionConnection: connection}
	stopCancelClose := context.AfterFunc(ctx, func() {
		_ = ownedConnection.Close()
	})
	defer func() {
		stopCancelClose()
		returnErr = errors.Join(returnErr, ownedConnection.Close())
	}()
	var ahead *inputReadAhead
	if peerTimeout > 0 {
		readCtx, stopRead := context.WithCancelCause(ctx)
		var pressure *inputPressure
		if coordinator != nil {
			pressure = coordinator.pressure
		}
		var policy *PositionPolicy
		if r, ok := requests.(*LeaseResponder); ok && r != nil {
			policy = r.Positions
		}
		ahead = startInputReadAheadWithHeartbeat(readCtx, ownedConnection, heartbeatReadLane(readCtx, runtime, now, peerTimeout, observer, pressure), stopRead, observer, pressure, policy)
		defer func() {
			stopRead(context.Canceled)
			_ = ownedConnection.Close()
			<-ahead.done
		}()
	}

	progress, _ := observer.(SessionProgressObserver)
	coordinatorProgress, _ := observer.(DispatchCoordinatorObserver)
	heartbeatProgress, _ := observer.(HeartbeatReceiveObserver)
	var previousKind transport.MessageKind
	var previousDispatchStarted, previousDispatchCompleted time.Time
	for {
		readStarted := time.Now()
		handoff.ReadProgress(ctx, handoff.ReadWaiting, readStarted, false)
		if progress != nil {
			progress.ObserveReadStarted(readStarted)
		}
		var frame transport.Frame
		var err error
		var controlReadAt time.Time
		var heartbeatObserved bool
		if ahead != nil {
			p := ahead.readFrame()
			frame, err, controlReadAt = p.frame, p.err, p.controlReadAt
			heartbeatObserved = p.heartbeatObserved
		} else {
			frame, err = ownedConnection.ReadFrame()
		}
		ctxErr := ctx.Err()
		if err != nil || ctxErr != nil {
			_ = ownedConnection.Close()
			var cause error
			if ctxErr != nil {
				cause = ctxErr
			} else {
				cause = classifyPeerReadFailure(connection, err)
			}
			abortErr := abortPendingLease(ctx, requests)
			stopCause := cause
			if abortErr != nil {
				stopCause = errors.Join(cause, abortErr)
			}
			result := failSessionWithLifecycle(ctx, coordinator, runtime, outbound, stopCause)
			if result == nil {
				result = stopCause
			}
			if abortErr == nil && cleanupresult.OnlyCause(result, stopCause) {
				return cleanupresult.Confirm(result)
			}
			return result
		}
		controlCtx := ctx
		readCompleted := time.Now()
		isCheck := frame.Kind == transport.MessageHeartbeat && coordinator != nil && coordinator.check != nil && len(frame.Payload) >= 3 && frame.Payload[2] != 0
		if frame.Kind == transport.MessageHeartbeat && !isCheck && !heartbeatObserved && heartbeatProgress != nil {
			heartbeatProgress.ObserveHeartbeatReceive(HeartbeatStart, readCompleted)
		}
		handoff.ReadProgress(ctx, handoff.ReadBetweenFrames, readCompleted, true)
		if frame.Kind == transport.MessageControl {
			controlCtx = handoff.WithControlRead(ctx, readCompleted)
			if ahead == nil {
				controlReadAt = readCompleted
			}
			controlCtx = handoff.WithControlQueue(controlCtx, controlReadAt, readCompleted)
			controlCtx = handoff.WithReadPredecessor(controlCtx, uint8(previousKind), previousDispatchStarted, previousDispatchCompleted, readStarted)
		}
		if progress != nil {
			progress.ObserveReadCompleted(readCompleted)
		}
		dispatchStarted := time.Now()
		handoff.ReadProgress(ctx, handoff.ReadDispatch, dispatchStarted, false)
		if progress != nil {
			progress.ObserveDispatchStarted(frame.Kind, dispatchStarted)
		}
		var observedAt time.Time
		var heartbeat HeartbeatObservation
		var pause *transport.MotionPause
		if ahead != nil && ahead.queue != nil && ahead.queue.policy != nil {
			pause = ahead.queue.policy.Pause
		}
		switch {
		case pause.Receiving() && frame.Kind != transport.MessageHeartbeat && frame.Kind != transport.MessageDisconnect && frame.Kind != transport.MessageMotionFence && !(frame.Kind == transport.MessageInput && ahead.path.Count() > 0):
			err = transport.ErrInvalidFrame
		case frame.Kind == transport.MessageMotionEnd:
			err = pause.ConfirmReturn(ctx, frame, func(stream control.InputStream) bool { return runtime.ReturnDrained(ctx, stream) })
		case frame.Kind == transport.MessageMotionFence:
			if !pause.Receiving() {
				err = transport.ErrInvalidFrame
				break
			}
			err = coordinator.Execute(ctx, func(FrameWriter) error {
				check, stop := context.WithTimeout(ctx, application.InputInjectionTimeout)
				defer stop()
				return pause.Resume(check, frame, func(stream control.InputStream) (int32, int32, error) {
					return runtime.MotionAnchor(check, stream, now, peerTimeout)
				})
			})
		case frame.Kind == transport.MessageMotionLost:
			if ahead == nil || ahead.queue == nil || ahead.queue.policy == nil || ahead.queue.policy.Recover == nil {
				err = transport.ErrInvalidFrame
				break
			}
			err = coordinator.Execute(ctx, func(FrameWriter) error {
				snap, e := runtime.SnapshotContext(ctx)
				if e != nil {
					return e
				}
				watch := runtime.LeaseWatch()
				if !snap.HasStream || snap.Control.State != control.StateInboundActive || snap.PressedCount != 0 || watch.Sealed || watch.SessionID != snap.InputStream.SessionID || watch.State != control.StateInboundActive {
					return transport.ErrInvalidFrame
				}
				return ahead.queue.policy.Recover(ctx, snap.InputStream)
			})
		case frame.Kind == transport.MessageEntryProbe:
			responder, ok := requests.(*LeaseResponder)
			if !ok {
				err = transport.ErrInvalidFrame
			} else {
				err = responder.confirmEntry(ctx, frame)
			}
		case frame.Kind == transport.MessageDisconnect:
			if len(frame.Payload) != 0 {
				err = transport.ErrInvalidFrame
			} else {
				err = ErrPeerDisconnectRequested
			}
		case frame.Kind == transport.MessageControl:
			observedAt = now()
			err = DispatchControlFrameWithLifecycle(controlCtx, frame, observedAt, runtime, requests, outbound)
			if err != nil {
				err = errors.Join(ErrPeerControlDispatch, err)
			}
		case frame.Kind == transport.MessageInput:
			var envelopes []control.InputEnvelope
			var move control.InputAction
			if ahead != nil && ahead.path.Count() == 0 {
				envelopes, move = ahead.pointerBatch(frame)
				if progress != nil {
					// These original frames were consumed from the bounded reader,
					// even though they share one injection/dispatch operation.
					for i := 1; i < len(envelopes); i++ {
						progress.ObserveReadCompleted(time.Now())
					}
				}
			}
			inputParent := ctx
			if ahead != nil {
				inputParent = ahead.ctx
			}
			inputCtx, complete := handoff.Input(inputParent, "receiver")
			inputCtx, stopInput := context.WithTimeout(inputCtx, application.InputInjectionTimeout)
			queued := time.Now()
			recorded := false
			if coordinatorProgress != nil {
				coordinatorProgress.ObserveDispatchCoordinatorWaiting(queued)
			}
			// Runtime owns sequence, pressed state and joined native cleanup.
			// Input performs no peer write and must not retain the semantic
			// writer permit while awaiting a local worker ACK.
			var positionResult application.InputDisposition
			err = func() (dispatchErr error) {
				if coordinatorProgress != nil {
					coordinatorProgress.ObserveDispatchCoordinatorAcquired(time.Now())
				}
				defer func() { complete(dispatchErr); recorded = true }()
				handoff.Record(inputCtx, handoff.InputCoordinator, time.Since(queued))
				if ahead != nil && ahead.path.Count() != 0 {
					var err error
					if pause.Receiving() {
						positionResult, err = runtime.CancelPositionPath(inputCtx, ahead.path, now, peerTimeout)
					} else if pause != nil {
						join := pause.Watch(inputCtx, ahead.path)
						positionResult, err = runtime.HandlePositionPathResult(inputCtx, ahead.path, now, peerTimeout)
						err = errors.Join(err, join())
						if pause.Receiving() && positionResult != application.InputDispositionApplied {
							err = errors.Join(err, transport.ErrInvalidFrame)
						}
					} else {
						positionResult, err = runtime.HandlePositionPathResult(inputCtx, ahead.path, now, peerTimeout)
					}
					if errors.Is(err, application.ErrInputLivenessExpired) {
						return errors.Join(ErrPeerLivenessExpired, err)
					}
					return err
				}
				// Even one pointer move is already decoded by pointerBatch.
				// Reuse it rather than decoding its identifiers a second time.
				if len(envelopes) > 0 {
					outcome, err := runtime.HandlePointerMoveBatchResult(inputCtx, envelopes, move, now, peerTimeout)
					if ahead.queue != nil && ahead.queue.policy != nil && ahead.queue.policy.StrictResult != nil {
						ahead.queue.policy.StrictResult(len(envelopes), outcome)
					}
					if errors.Is(err, application.ErrInputLivenessExpired) {
						return errors.Join(ErrPeerLivenessExpired, err)
					}
					return err
				}
				return DispatchInputFrame(inputCtx, frame, observedInputRuntime{runtime, now, peerTimeout})
			}()
			if !recorded {
				complete(err)
			}
			stopInput()
			if err == nil && positionResult != 0 && ahead.queue.policy.Settle != nil {
				err = ahead.queue.policy.Settle(ctx, ahead.path, positionResult == application.InputDispositionApplied)
			}
			if err != nil {
				err = errors.Join(ErrPeerInputDispatch, err)
				if ahead != nil {
					err = errors.Join(err, context.Cause(ahead.ctx))
				}
			}
		case frame.Kind == transport.MessageHeartbeat:
			if isCheck {
				heartbeatObserved = true // Never report a transport check as lease progress.
				err = coordinator.handleLinkCheck(ctx, frame.Payload)
				break
			}
			if heartbeatObserved {
				break
			} // Already validated on this exact active lease.
			if heartbeatProgress != nil {
				heartbeatProgress.ObserveHeartbeatReceive(HeartbeatGate, time.Now())
			}
			if coordinatorProgress != nil {
				coordinatorProgress.ObserveDispatchCoordinatorWaiting(time.Now())
			}
			err = coordinateDispatch(ctx, coordinator, func() error {
				if heartbeatProgress != nil {
					heartbeatProgress.ObserveHeartbeatReceive(HeartbeatWork, time.Now())
				}
				if coordinatorProgress != nil {
					coordinatorProgress.ObserveDispatchCoordinatorAcquired(time.Now())
				}
				// After normal return, the dispatcher must still validate and
				// drain the exact retired heartbeat (ADR 0020). Only active
				// leases have a deadline; other identities remain rejected.
				cleanupCtx, cancel := context.WithTimeout(ctx, CleanupTimeout)
				defer cancel()
				snapshot, snapshotErr := runtime.SnapshotContext(cleanupCtx)
				if snapshotErr != nil {
					return snapshotErr
				}
				state := snapshot.Control.State
				observedAt = now()
				if peerTimeout > 0 && (state == control.StateInboundActive || state == control.StateOutboundActive) {
					faulted, livenessErr := runtime.CheckLivenessNow(cleanupCtx, now, peerTimeout)
					if livenessErr != nil {
						return livenessErr
					}
					if faulted {
						return ErrPeerLivenessExpired
					}
				}
				var dispatchErr error
				heartbeat, dispatchErr = DispatchHeartbeatFrame(cleanupCtx, frame, observedAt, runtime)
				return dispatchErr
			})
			if heartbeatProgress != nil {
				stage := HeartbeatComplete
				if err != nil {
					stage = HeartbeatFailed
				}
				heartbeatProgress.ObserveHeartbeatReceive(stage, time.Now())
			}
			if err != nil {
				err = errors.Join(ErrPeerHeartbeatDispatch, err)
			}
		default:
			err = transport.ErrUnsupportedFrame
		}
		dispatchCompleted := time.Now()
		previousKind, previousDispatchStarted, previousDispatchCompleted = frame.Kind, dispatchStarted, dispatchCompleted
		handoff.ReadProgress(ctx, handoff.ReadBetweenFrames, dispatchCompleted, false)
		if progress != nil {
			progress.ObserveDispatchCompleted(dispatchCompleted)
		}
		if err != nil {
			// Retire an authenticated stop's lease under its writer coordinator
			// before deferred socket closure. A heartbeat must not see an active
			// lease on a transport this dispatcher has already closed.
			if err != ErrPeerDisconnectRequested {
				_ = ownedConnection.Close()
			}
			abortErr := abortPendingLease(ctx, requests)
			cause := errors.Join(err, abortErr)
			result := failSessionWithLifecycle(ctx, coordinator, runtime, outbound, cause)
			// Dispatch can race another component retiring the lease. Retain
			// its failure while distinguishing completed cleanup from failure.
			if abortErr == nil && cleanupresult.OnlyCause(result, cause) {
				return cleanupresult.Confirm(result)
			}
			return result
		}
		if frame.Kind == transport.MessageHeartbeat && !heartbeatObserved && observer != nil {
			observer.ObserveHeartbeatReceived(heartbeat.SessionID, heartbeat.ObservedAt)
		}
	}
}

type pendingLeaseAborter interface {
	AbortPending(context.Context) error
}

func abortPendingLease(ctx context.Context, requests LeaseRequestHandler) error {
	aborter, ok := requests.(pendingLeaseAborter)
	if !ok {
		return nil
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), CleanupTimeout)
	defer cancel()
	return aborter.AbortPending(cleanupCtx)
}

func classifyPeerReadFailure(connection SessionConnection, readErr error) error {
	if state, ok := connection.(localInterruptState); ok && state.LocalInterruptObserved() {
		state.ObserveReadAfterLocalInterrupt()
		return errors.Join(ErrPeerReadAfterLocalInterrupt, state.LocalInterruptCause(), readErr)
	}
	if errors.Is(readErr, io.EOF) && !errors.Is(readErr, transport.ErrInvalidFrame) {
		return errors.Join(ErrPeerRemoteEOF, io.ErrUnexpectedEOF)
	}
	if errors.Is(readErr, io.ErrUnexpectedEOF) || errors.Is(readErr, transport.ErrFramePayloadTruncated) {
		return errors.Join(ErrPeerFrameTruncated, readErr)
	}
	return errors.Join(ErrPeerReadFailure, readErr)
}

type sessionConnectionOwner struct {
	SessionConnection
	closeOnce sync.Once
	closeErr  error
}

func (connection *sessionConnectionOwner) Close() error {
	connection.closeOnce.Do(func() {
		connection.closeErr = connection.SessionConnection.Close()
	})
	return connection.closeErr
}

func failSessionWithLifecycle(
	ctx context.Context,
	coordinator *SessionWriteCoordinator,
	runtime *application.SessionRuntime,
	outbound OutboundLifecycle,
	cause error,
) error {
	if outbound != nil {
		if cause == nil {
			cause = errors.New("peer session terminated")
		}
		return outbound.Fail(ctx, cause)
	}
	if coordinator != nil {
		return failRuntimeCoordinated(ctx, coordinator, runtime, cause, nil)
	}
	return failSession(ctx, runtime, cause)
}

func coordinateDispatch(ctx context.Context, coordinator *SessionWriteCoordinator, dispatch func() error) error {
	if coordinator == nil {
		return dispatch()
	}
	return coordinator.Execute(ctx, func(FrameWriter) error { return dispatch() })
}

func failSession(ctx context.Context, runtime *application.SessionRuntime, cause error) error {
	if cause == nil {
		cause = errors.New("peer session terminated")
	}
	if err := failRuntime(ctx, runtime, cause); err != nil {
		return err
	}
	return cause
}
