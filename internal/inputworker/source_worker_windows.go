//go:build windows

package inputworker

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/logindiag"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/syncgate"
	"github.com/0disoft/krasis/internal/wininput"
)

type sourceWriter struct {
	ctx          context.Context
	mu           syncgate.Mutex
	gateOwner    atomic.Uint32 // Fixed holder/stage sample, diagnostics only.
	channel      *Channel
	binding      Binding
	sequence     uint64
	broken       bool       // Under mu; an attempted failed write cannot carry further frames.
	interruptMu  sync.Mutex // Only write admission and interruption; never held during I/O.
	writeOrigin  byte
	inputStopped bool
	epoch        atomic.Uint64
	started      atomic.Bool
	heartbeat    *sourceHeartbeatProgress
	activation   atomic.Pointer[sourceActivationFence]
	boundary     *sourceBoundaryWindow
	actions      *sourceActionWindow
}

func (w *sourceWriter) send(p sourcePacket, current func() bool) error {
	return w.write(p, current, false)
}
func (w *sourceWriter) write(p sourcePacket, current func() bool, retirement bool) error {
	return w.writePacket(p, current, retirement, false)
}

func (w *sourceWriter) writePacket(p sourcePacket, current func() bool, retirement, completedReply bool) error {
	return w.writePacketContext(nil, p, current, retirement, completedReply)
}

func (w *sourceWriter) writePacketContext(ctx context.Context, p sourcePacket, current func() bool, retirement, completedReply bool) error {
	return w.writePacketContextChecked(ctx, p, current, retirement, completedReply, false)
}

func (w *sourceWriter) writePacketContextChecked(ctx context.Context, p sourcePacket, current func() bool, retirement, completedReply, pointer bool) error {
	if pointer && (p.kind != sourceAction || p.action.Kind != control.InputPointerMove || retirement || completedReply) {
		return ErrProtocol
	}
	if !w.started.Load() && (p.kind == sourceAction || p.kind == sourceBoundary || p.kind == sourceReturn) {
		return nil
	}
	if p.kind == sourceAction && !retirement && !completedReply && w.actions != nil {
		// Backpressure belongs outside the shared writer and its I/O budget,
		// just like boundary credit. Both caller and capture-owner cancellation
		// stop this wait; no authority proof survives it.
		if err := w.reserveAction(ctx); err != nil {
			return sourceTransportFailure(err)
		}
		retained := false
		defer func() {
			if !retained {
				w.actions.credit <- struct{}{}
			}
		}()
		// Keep the reservation until a successfully submitted frame is consumed.
		return w.writePacketAdmitted(ctx, p, current, false, false, pointer, &retained)
	}
	return w.writePacketAdmitted(ctx, p, current, retirement, completedReply, pointer, nil)
}

func (w *sourceWriter) reserveAction(ctx context.Context) error {
	// Normal input adds no timer, context or callback. The operation below
	// still checks both lifetimes before authority or bytes can escape.
	select {
	case <-w.actions.credit:
		return nil
	default:
	}
	if ctx == nil {
		ctx = w.ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if w.ctx == nil || ctx == w.ctx {
		return w.actions.acquire(ctx)
	}
	wait, stop := context.WithCancel(ctx)
	defer stop()
	unlink := context.AfterFunc(w.ctx, stop)
	defer unlink()
	if w.ctx.Err() != nil {
		stop()
	}
	return w.actions.acquire(wait)
}

func (w *sourceWriter) writePacketAdmitted(ctx context.Context, p sourcePacket, current func() bool, retirement, completedReply, pointer bool, retained *bool) error {
	ctx, cancel := w.operation(ctx, retirement || completedReply)
	defer cancel()
	var progress *sourceHeartbeatProgress
	if p.kind == sourceReply && p.op == sourceHeartbeat {
		progress = w.heartbeat
	}
	if progress != nil {
		ctx = progress.presence.context(ctx)
	}
	if retirement {
		if err := w.mu.LockContext(ctx); err != nil {
			return w.gateFailure(err)
		}
	} else if completedReply || p.kind == sourceReply && p.op == sourceHeartbeat {
		if err := w.lockReply(ctx, progress); err != nil {
			return err
		}
	} else if pointer {
		if err := w.lockPointer(ctx); err != nil {
			return sourceTransportFailure(err)
		}
	} else {
		// Full WTS/SCM authorization may block. It must not own the wire gate
		// needed by keepalive replies. Admit a fresh proof only with immediate
		// TryLock success; after contention, wait without a proof and recheck.
		if err := w.lockAuthorized(ctx, false); err != nil {
			return sourceTransportFailure(err)
		}
	}
	origin := p.kind
	if retirement {
		origin = sourceRetired
	}
	w.gateStage(origin, sourceGatePrepare)
	defer w.unlockGate()
	var activationGate uint64
	if p.kind == sourceReply && p.op == sourceActivate {
		activationGate = workerIPCTick()
	}
	if !w.started.Load() && (p.kind == sourceAction || p.kind == sourceBoundary || p.kind == sourceReturn) {
		return nil
	}
	if current != nil && !current() {
		return control.ErrSourceActionDiscarded
	}
	// All native proof work completed before immediate gate admission. No native
	// query may hold serialization needed by a heartbeat or joined retirement.
	w.gateStage(origin, sourceGatePrepare)
	p.sequence, p.binding = w.sequence+1, w.binding
	if progress != nil {
		p.timing = progress.replyTiming()
	}
	data, err := encodeSourcePacket(p)
	if err != nil {
		return err
	}
	// The native presence query above can outlive the source generation.
	// Recheck after that wait and encoding, before any bytes or sequence escape.
	if current != nil && !current() {
		return control.ErrSourceActionDiscarded
	}
	writeDone := func() {}
	if progress != nil {
		writeDone = progress.measure(heartbeatReplyWrite)
	}
	w.gateStage(origin, sourceGateWrite)
	wire := data[:]
	if p.kind == sourceReply && p.op == sourceActivate && p.captureIPC != nil {
		wire = appendSourceActivationIPC(data, p.captureIPC.clocks, activationGate, workerIPCTick(), p.captureIPC.readAuthority)
	}
	if retained != nil {
		w.actions.append(p.sequence)
	}
	err = w.writeSequenced(ctx, wire, p.sequence, origin)
	if retained != nil {
		if err == nil {
			*retained = true
		} else {
			*retained = !w.actions.rollback(p.sequence)
		}
	}
	writeDone()
	if progress != nil && err == nil {
		progress.stage = heartbeatReplied
	}
	return err
}

// Caller owns mu. Only native pre-submission proof (or failure to configure a
// deadline) can leave the sequence untouched. No failed operation is replayed:
// this permits only a later, distinct joined-retirement frame to remain valid.
// Partial/attempted failures poison the stream, even when Write reports zero.
func (w *sourceWriter) writeSequenced(ctx context.Context, data []byte, sequence uint64, origin byte) error {
	if w.broken {
		return sourceTransportFailure(ErrProtocol)
	}
	if err := ctx.Err(); err != nil {
		return sourceTransportFailure(err)
	}
	deadline, _ := ctx.Deadline()
	err := w.writeFrame(data, deadline, origin)
	if failure, ok := err.(*sourceIOFailure); ok {
		failure.origin = origin // The failed local call has one owner.
	}
	if err != nil {
		var failure *sourceIOFailure
		if errors.As(err, &failure) && (failure.stage == "deadline" || failure.unsubmitted) {
			return sourceTransportFailure(err)
		}
		w.broken = true
	}
	w.sequence = sequence
	return sourceTransportFailure(err)
}

func (w *sourceWriter) SendAction(ctx context.Context, action control.InputAction, current func() bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := w.awaitActivation(ctx, current); err != nil {
		return err
	}
	err := w.writePacketContextChecked(ctx, sourcePacket{kind: sourceAction, reply: w.epoch.Load(), action: action}, current, false, false, action.Kind == control.InputPointerMove)
	var proof *sourcePointerProofExpired
	if errors.As(err, &proof) && ctx.Err() == nil && (w.ctx == nil || w.ctx.Err() == nil) {
		return nil // No bytes/sequence or input effect; never replay this stale delta.
	}
	var failure *sourceIOFailure
	if action.Kind == control.InputPointerMove && ctx.Err() == nil && (w.ctx == nil || w.ctx.Err() == nil) &&
		errors.As(err, &failure) && failure.unsubmitted && errors.Is(failure, os.ErrDeadlineExceeded) {
		// A native pre-submission proof means this relative movement never
		// reached the pipe or consumed a sequence. Drop only this stale sample,
		// as the pointer queue already does under load. Never replay it or hide
		// key/button transitions, authority failures, or attempted writes.
		return nil
	}
	return err
}
func (w *sourceWriter) Fail(context.Context, error) error { return nil }

type sourcePointerQueue struct {
	events    chan sourcePacket
	axis      atomic.Uint32
	emergency wininput.EmergencyReleaseDetector
	session   *wininput.SourceSession
}

const (
	sourceAxisHorizontal uint32 = iota
	sourceAxisAwaitingStart
	sourceAxisVertical
)

func (q *sourcePointerQueue) BoundaryAxis() (vertical, ready bool) {
	axis := q.axis.Load()
	return axis == sourceAxisVertical, axis != sourceAxisAwaitingStart
}

func (q *sourcePointerQueue) Observe(a control.InputAction, x int32) error {
	return q.ObserveHeight(a, x, 0)
}

func (q *sourcePointerQueue) ObserveHeight(a control.InputAction, x int32, height control.EdgeHeight) error {
	if q.emergency.Observe(a) {
		q.session.Abort(wininput.ErrEmergencyRelease)
		return wininput.ErrEmergencyRelease
	}
	// Active movement already travels as sourceAction. Boundary decisions are
	// local-only: the orchestrator cannot begin another lease while this source
	// is active. Keep emergency detection above this filter and resume ordered
	// edge/rearm samples immediately when local control returns.
	if a.Kind == control.InputPointerMove && !q.session.Active() {
		select {
		case q.events <- sourcePacket{kind: sourceBoundary, action: a, x: x, height: height}:
		default:
		}
	}
	return nil
}

// The child owns native suppression and physical pressed state. The medium
// agent keeps mTLS, outbound lease negotiation and the network action sender.
func runSourceCapture(ctx context.Context, channel, service *Channel, lease Lease, ready func() error, exit *logindiag.SourceExit) (result error) {
	if exit == nil {
		return ErrProtocol
	}
	*exit = emptySourceExit()
	if !lease.Capture || lease.Presentation {
		return ErrProtocol
	}
	pipe, ok := channel.stream.(*pipeConn)
	if !ok {
		return ErrProtocol
	}
	run, cancel := context.WithDeadline(ctx, lease.ExpiresAt)
	defer cancel()
	authorize := sourceCaptureAuthorization(run, service, channel)
	var heartbeat sourceHeartbeatProgress
	hook, err := wininput.NewProtectedSourceHook(authorize)
	if err != nil {
		return err
	}
	var pressedEvidence atomic.Uint32
	hook.SetAdmissionReporter(func(code string) { pressedEvidence.Store(uint32(sourcePressedEvidence(code))) })
	writer := &sourceWriter{ctx: run, channel: channel, binding: lease.Binding, heartbeat: &heartbeat, boundary: newSourceBoundaryWindow(), actions: newSourceActionWindow()}
	session, err := wininput.NewSourceSession(1024, writer)
	if err != nil {
		return err
	}
	queue := &sourcePointerQueue{events: make(chan sourcePacket, 64), session: session}
	queue.axis.Store(sourceAxisAwaitingStart)
	boundaryStart, boundaryDone := make(chan struct{}), make(chan error, 1)
	go func() {
		var err error
		select {
		case <-boundaryStart:
			err = pumpSourceBoundaries(run, queue.events, writer.sendBoundaries)
		case <-run.Done():
			err = run.Err()
		}
		boundaryDone <- err
		if err != nil {
			cancel()
		}
	}()
	sourceReady := make(chan struct{})
	hookReady := make(chan struct{})
	sourceDone, hookDone := make(chan error, 1), make(chan error, 1)
	go func() { sourceDone <- session.RunWithReady(run, func() { close(sourceReady) }); cancel() }()
	go func() {
		select {
		case <-sourceReady:
		case <-run.Done():
			hookDone <- run.Err()
			return
		}
		hookDone <- hook.RunWithBoundary(run, session, queue, func() { close(hookReady) })
		cancel()
	}()
	var stopping *sourcePacket
	var firstCommandFailure error
	defer func() {
		cancel()
		capture, sender := <-hookDone, <-sourceDone
		// No advisory writer may survive the final retirement frame. Joining
		// this sender also preserves a real preflight/write failure on cleanup.
		boundary := <-boundaryDone
		exit.Capture = "joined"
		if !sourceTransitionOnly(capture, run.Err() == context.DeadlineExceeded) && !wininput.SourceHookProgressRetiredOnly(capture) {
			exit.Capture = "failed"
		}
		if started, senderJoined, interruptJoined := session.CleanupCompletion(); started {
			exit.Sender, exit.Interrupt = joinedSourceState(senderJoined), joinedSourceState(interruptJoined)
		}
		// Preserve the first rejected command ahead of a later command failure.
		// Concrete native/authority details still take priority in the report.
		result = errors.Join(firstCommandFailure, result, boundary)
		emergency := errors.Is(errors.Join(result, capture, sender), wininput.ErrEmergencyRelease)
		result = sourceCaptureFinal(result, capture, sender, run.Err() == context.DeadlineExceeded)
		result = sourceCaptureQueryRetirement(result, channel, service)
		response := sourceFinalPacket(stopping, result, emergency)
		delivery := writer.write(response, nil, true)
		exit.Retirement = sourceRetirementOutcome(response.status, delivery)
		result = sourceRetirementDelivery(result, delivery)
		if closeErr := channel.Close(); closeErr != nil {
			result = errors.Join(result, ErrRecovery, &workerReportFailure{operation: "source-channel-close", cause: closeErr})
		}
		// Both command/watchdog callers have joined. A service query may still
		// own native handles, so the service report must not claim cleanup yet.
		// Keep its control pipe open for the final report; bootstrap retires it.
		result = sourceCaptureQueriesRetired(result, service)
	}()
	select {
	case <-hookReady:
	case <-run.Done():
		return run.Err()
	}
	if ready() != nil {
		return ErrAuthority
	}
	// Events cannot precede the service's readiness receipt on the shared pipe.
	var sequence uint64
	readContext, stopReads := context.WithCancel(context.Background())
	defer stopReads()
	interruptReads := context.AfterFunc(run, stopReads)
	defer interruptReads()
	reader := sourceContextReader{ctx: readContext, read: pipe.readContext}
	var cursorPending atomic.Bool
	read := func() (sourcePacket, error) {
		var detail *sourcePresenceTiming
		authorizeCommand := func(op byte) error {
			ctx := run
			if op == sourceActivate {
				detail = &sourcePresenceTiming{}
				ctx = detail.context(ctx)
			}
			return authorizeSourceReadProgress(ctx, service, channel, op, &heartbeat)
		}
		deadline := time.Now().Add(sourceReadTimeout(writer.started.Load(), session.Active() || cursorPending.Load()))
		if err := channel.stream.SetReadDeadline(deadline); err != nil {
			return sourcePacket{}, sourceTransportFailure(errors.Join(ErrAuthority, err))
		}
		frame := &sourceFrameReader{Reader: reader, setDeadline: channel.stream.SetReadDeadline, deadline: deadline}
		p, err := readSourceCommandAuthorized(frame, readContext, lease.Binding, sequence, authorizeCommand)
		if err == nil {
			sequence = p.sequence
			if p.captureIPC != nil && detail != nil {
				p.captureIPC.readAuthority = detail.detail()
			}
		}
		return p, err
	}
	first, err := read()
	if err != nil {
		exit.Reader = sourceReaderOutcome(err)
		return err
	}
	exit.Reader = "stopped"
	if first.op != sourceStart {
		exit.Reader = "invalid"
		return ErrProtocol
	}
	if err := writer.sendCompletedReply(first, sourcePacket{kind: sourceReply, op: sourceStart, reply: first.sequence}); err != nil {
		return err
	}
	axis := sourceAxisHorizontal
	if first.vertical {
		axis = sourceAxisVertical
	}
	queue.axis.Store(axis)
	writer.started.Store(true)
	close(boundaryStart)
	presenceDone := make(chan error, 1)
	go func() {
		err := watchSourcePresence(run, func() error { return authorizeSourceWatchdog(run, service, channel) })
		presenceDone <- err
		if err != nil {
			cancel()
		}
	}()
	defer func() {
		cancel()
		if err := <-presenceDone; err != nil {
			exit.Reader = "authority"
			result = errors.Join(result, sourceTransportFailure(&sourceReaderFailure{operation: "source-reader-authority", cause: err}))
		}
	}()
	exit.Command = "ok"
	requests := make(chan sourcePacket, 1)
	// Retain ordered reader admission without forcing the dispatcher to wait
	// for the reader to be scheduled after every completed ACK. At most one
	// command is outstanding, so a single completion slot is sufficient.
	completed := make(chan struct{}, 1)
	readDone := make(chan error, 1)
	wininput.StartSourceIPCReader(func() {
		readDone <- pumpSourceCommandsOrdered(run, read, requests, cancel, completed, writer.handleSourceMaintenance)
	})
	// Retire only this read; the final native response still needs the writer.
	defer func() {
		cancel()
		stopReads()
		readerErr := <-readDone
		heartbeat.snapshot(exit)
		exit.Reader = sourceReaderOutcome(readerErr)
		result = errors.Join(result, readerErr)
	}()
	var pendingReturn uint64
	var cursorPrepared func()
	var cursorSequence uint64
	return hook.WithSourceCommandDesktop(run, func(commandContext context.Context) error {
		for {
			work, err := nextSourceWork(run, requests, nil, session.LocalReturns())
			if err != nil {
				return err
			}
			switch p := work.packet; p.kind {
			case sourceReturn:
				pendingReturn = work.returnGeneration
				if err := writer.send(sourcePacket{kind: sourceReturn, reply: writer.epoch.Load()}, nil); err != nil {
					return err
				}
			case sourceCommand:
				if p.op == sourceStop {
					stopping = &p
					return nil
				}
				response := sourcePacket{kind: sourceReply, op: p.op, reply: p.sequence}
				var activation *sourceActivationFence
				if p.op == sourceActivate {
					response.captureIPC = &sourceActivationTrace{}
					if p.captureIPC != nil {
						response.captureIPC.clocks = p.captureIPC.clocks
						response.captureIPC.readAuthority = p.captureIPC.readAuthority
					}
					response.captureIPC.clocks[2] = workerIPCTick()
					activation = writer.beginActivation(p.sequence)
				}
				operation := func() error {
					switch p.op {
					case sourceAdmit:
						pressedEvidence.Store(0)
						decision, failure := hook.AdmitBoundary(run, control.BoundaryIntent{})
						response.decision = decision
						if failure == nil {
							response.pressedEvidence = byte(pressedEvidence.Load())
						}
						return failure
					case sourceActivate:
						writer.epoch.Store(p.sequence)
						if err := activateSourceSession(session); err != nil {
							writer.epoch.Store(0)
							return err
						}
						var activationErr error
						response.capture, response.captureExact, activationErr = activateSourceCaptureProfile(hook.SourceCapture())
						if activationErr != nil {
							session.Deactivate()
							writer.epoch.Store(0)
							return activationErr
						}
					case sourceDeactivate:
						session.Deactivate()
						writer.epoch.Store(0)
						if capture, ok := hook.SourceCapture().(wininput.SourceProfiledDeactivation); ok {
							profile := control.WithEdgeHeight(commandContext, p.height)
							if vertical, _ := queue.BoundaryAxis(); vertical {
								profile = control.WithVerticalReturn(profile)
							}
							capture.DeactivateProfile(profile)
						} else {
							hook.SourceCapture().Deactivate()
						}
						if hook.SourceCapture().Active() {
							return ErrRecovery
						}
						session.CompleteLocalReturn(pendingReturn)
						pendingReturn = 0
					case sourceHeartbeat:
					case sourceCursorPrepare:
						hook.RestoreReturnCursor()
						var prepareErr error
						cursorPrepared, prepareErr = hook.PrepareReturnCursorChecked()
						if prepareErr != nil {
							return prepareErr
						}
						cursorSequence = p.sequence
						cursorPending.Store(cursorPrepared != nil)
						if cursorPrepared == nil {
							response.status = sourceCursorUnavailable
						}
					case sourceCursorShow:
						if cursorPrepared == nil || p.reply != cursorSequence {
							return ErrProtocol
						}
						cursorPrepared()
						cursorPrepared = nil
						cursorPending.Store(false)
					case sourceCursorRestore:
						cursorPrepared = nil
						cursorPending.Store(false)
						cursorSequence = 0
						hook.RestoreReturnCursor()
					case sourceStart:
						return ErrProtocol
					default:
						return ErrProtocol
					}
					return nil
				}
				// State retirement operates on the existing native owner. It must
				// remain available while the desktop is between Default/Winlogon.
				timing, err := executeSourceCommand(commandContext, p.op, hook.ExecuteSourceDesktop, operation)
				if p.op == sourceActivate {
					response.captureIPC.clocks[3] = workerIPCTick()
				}
				response.timing = timing
				err = sourceCommandFailed(p.op, err)
				if exit.Command == "not_started" || exit.Command == "ok" {
					exit.Command = sourceCommandOutcome(err)
				}
				if p.op == sourceAdmit && err != nil {
					if !sourceRetryableInspection(err) {
						// No generic negative query ACK: it would erase authority or
						// cleanup failure before the worker's final report arrives.
						if sourceCleanupUncertain(err) {
							return errors.Join(ErrRecovery, err)
						}
						return err
					}
					err = &sourceInspectionRejected{cause: err}
				}
				if err != nil {
					if firstCommandFailure == nil {
						firstCommandFailure = err
					}
					response.status = 1
					response.decision = 0
					response.pressedEvidence = 0
				}
				if failure := writer.completeSourceCommand(p, response, err, activation); failure != nil {
					return failure
				}
				select {
				case completed <- struct{}{}:
				case <-run.Done():
					return run.Err()
				}
			}
		}
	})
}

var _ peer.BoundaryAdmissionGate = (*CaptureSource)(nil)
