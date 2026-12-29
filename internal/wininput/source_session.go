package wininput

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/cleanupresult"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/handoff"
)

const MaxSourceQueueCapacity = 65536

const SourceCleanupTimeout = 2 * time.Second

var (
	ErrSourceQueueOverflow     = errors.New("source input queue overflow")
	ErrSourceSession           = errors.New("source input session failed")
	ErrSourceCleanupIncomplete = errors.New("source cleanup completion unconfirmed")
)

type SourceSink interface {
	// SendAction must check isCurrent after acquiring its semantic write lock,
	// before assigning the action to an outbound session.
	SendAction(context.Context, control.InputAction, func() bool) error
	Interrupt(error) error
	Fail(context.Context, error) error
}

type SourceActivation interface {
	Activate() error
	Deactivate()
	Active() bool
}

// Optional activation diagnostics; existing adapters keep SourceActivation.
type SourceProfiledActivation interface {
	SourceActivation
	ActivateProfile(context.Context) error
}

// Optional return/rollback diagnostics keep the same attempt on the native owner.
type SourceProfiledDeactivation interface {
	SourceActivation
	DeactivateProfile(context.Context)
}

type SourceWheelOwnership interface {
	SourceActivation
	OwnsWheel() bool
}

type SourcePipelineObserver interface {
	ObserveWheelHook()
	ObserveWheelSynthesized()
	ObserveWheelRaw()
	ObserveWheelWindow()
	ObserveWheelCaptureActivated()
	ObserveWheelCaptureDeactivated()
	ObserveWheelForegroundFallback(result SourceForegroundFallbackResult)
	ObserveWheelFocusRestoreFallback(result SourceFocusRestoreFallbackResult)
	ObserveWheelFocusRestore(result SourceFocusRestoreResult)
	ObserveWheelPostHideFocus(result SourcePostHideFocusResult)
	ObserveActiveHookMouseMove()
	ObserveActiveHookMouseButton()
	ObserveWheelMapped()
	ObserveWheelQueue(SourceQueueOfferResult)
	ObserveSourceQueueEnqueued(depth uint64)
	ObserveSourceQueueDequeued(residence time.Duration)
	ObserveSourceQueueDiscardedStale()
}

// SourceQueueObserver receives aggregate queue events without physical input data.
// Implementations on a hook callback must not wait or perform I/O.
type SourceQueueObserver interface {
	ObserveSourceQueueEnqueued(depth uint64)
	ObserveSourceQueueDequeued(residence time.Duration)
	ObserveSourceQueueDiscardedStale()
}

type SourceQueueCoalescedObserver interface {
	ObserveSourceQueueCoalesced()
}

type SourceForegroundFallbackResult uint8

const (
	SourceForegroundFallbackSucceeded SourceForegroundFallbackResult = iota + 1
	SourceForegroundFallbackAttachFailed
	SourceForegroundFallbackDetachFailed
	SourceForegroundFallbackAPIRejected
	SourceForegroundFallbackVerificationLost
)

type SourceFocusRestoreFallbackResult uint8

const (
	SourceFocusRestoreFallbackSucceeded SourceFocusRestoreFallbackResult = iota + 1
	SourceFocusRestoreFallbackAttachFailed
	SourceFocusRestoreFallbackDetachFailed
	SourceFocusRestoreFallbackAPIRejected
	SourceFocusRestoreFallbackVerificationLost
)

type SourceFocusRestoreResult uint8

const (
	SourceFocusRestoreSkipped SourceFocusRestoreResult = iota + 1
	SourceFocusRestoreSucceeded
	SourceFocusRestoreAPIRejected
	SourceFocusRestoreVerificationLost
)

type SourcePostHideFocusResult uint8

const (
	SourcePostHideFocusRecovered SourcePostHideFocusResult = iota + 1
	SourcePostHideFocusUnavailable
	SourcePostHideFocusCaptureRetained
)

type SourceQueueOfferResult uint8

const (
	SourceQueueAccepted SourceQueueOfferResult = iota + 1
	SourceQueueRejectedInactive
	SourceQueueRejectedInvalid
	SourceQueueRejectedOverflow
)

type queuedAction struct {
	pauseStamp uint64
	generation uint64
	action     control.InputAction
	queuedAt   time.Time
	move       atomic.Uint64 // Coalescing vs single sender claim; metadata stays immutable.
}

type SourceSession struct {
	pause             *control.MotionPause
	suppressedButtons uint32 // queueMu

	orderedMotion    bool
	crossing         entryMotion // physicalMu, current outbound request only
	sink             SourceSink
	observer         SourcePipelineObserver
	queueObserver    SourceQueueObserver
	cleanup          time.Duration
	cleanupState     atomic.Uint32
	queue            chan *queuedAction
	queueDepth       atomic.Int64
	motionWaiting    atomic.Bool
	motionWake       chan struct{}
	queueMu          sync.Mutex    // Ordered producers only; the sender never acquires it.
	pendingMove      *queuedAction // queueMu; may retain the last claimed move until the next offer.
	faults           chan error
	yields           chan uint64
	yieldPending     uint64 // stateMu; prevents a new lease until local-return cleanup finishes.
	now              func() time.Time
	started          atomic.Bool
	terminal         atomic.Bool
	stateMu          sync.RWMutex // When both are needed: stateMu before physicalMu.
	physicalMu       sync.Mutex
	physicalHeld     map[physicalPress]struct{}
	physicalCheck    func() bool
	rawActivation    func(func(context.Context) error) error // physicalMu; Windows native queue owner.
	physicalRevision uint64                                  // physicalMu; invalidates native inspection across local input/owner changes.
	capturePaused    bool                                    // physicalMu; native owner replacement fences new grants.
	active           atomic.Bool                             // Published inside stateMu transactions; hook reads never wait.
	generation       atomic.Uint64                           // Lease state only; never a native desktop/authority cache.
	faultSent        atomic.Bool
}

func NewSourceSession(capacity int, sink SourceSink) (*SourceSession, error) {
	return NewSourceSessionObserved(capacity, sink, nil)
}

func NewSourceSessionObserved(capacity int, sink SourceSink, observer SourcePipelineObserver) (*SourceSession, error) {
	return NewSourceSessionWithObservers(capacity, sink, observer, nil)
}

func NewSourceSessionWithObservers(capacity int, sink SourceSink, observer SourcePipelineObserver, queueObserver SourceQueueObserver) (*SourceSession, error) {
	if capacity <= 0 || capacity > MaxSourceQueueCapacity {
		return nil, fmt.Errorf("source queue capacity must be between 1 and %d", MaxSourceQueueCapacity)
	}
	if sink == nil {
		return nil, errors.New("source sink is required")
	}
	return &SourceSession{
		sink:          sink,
		observer:      observer,
		queueObserver: queueObserver,
		cleanup:       SourceCleanupTimeout,
		queue:         make(chan *queuedAction, capacity),
		motionWake:    make(chan struct{}, 1),
		faults:        make(chan error, 1),
		yields:        make(chan uint64, 1),
		now:           time.Now,
	}, nil
}

func (session *SourceSession) Activate() error {
	if session == nil || !session.started.Load() || session.terminal.Load() {
		return errors.New("source session worker is not running")
	}
	session.physicalMu.Lock()
	if session.capturePaused {
		session.physicalMu.Unlock()
		return errors.New("source capture is being prepared")
	}
	if len(session.physicalHeld) != 0 {
		session.physicalMu.Unlock()
		return errors.New("physical input is held during source activation")
	}
	check, revision, rawActivation := session.physicalCheck, session.physicalRevision, session.rawActivation
	session.physicalMu.Unlock()
	// Native queries may yield. Never make the low-level hook wait for them.
	// The final ledger/revision check rejects even a complete local down/up or
	// native-owner replacement that occurred while this inspection was running.
	if check != nil && check() {
		return errors.New("physical input is held during source activation")
	}
	if rawActivation != nil {
		if session.active.Load() {
			return errors.New("source session is already active")
		}
		return rawActivation(func(ctx context.Context) error {
			return session.commitActivation(ctx, revision)
		})
	}
	return session.commitActivation(context.Background(), revision)
}

func (session *SourceSession) commitActivation(ctx context.Context, revision uint64) error {
	// Wait for state before entering the physical callback gate. All operations
	// needing both locks use stateMu -> physicalMu, with no native work inside.
	session.stateMu.Lock()
	defer session.stateMu.Unlock()
	session.physicalMu.Lock()
	defer session.physicalMu.Unlock()
	if session.capturePaused || len(session.physicalHeld) != 0 ||
		revision != session.physicalRevision || revision == ^uint64(0) {
		return errors.New("physical input changed during source activation")
	}
	if session.terminal.Load() || !session.started.Load() {
		return errors.New("source session worker has stopped")
	}
	if session.yieldPending != 0 {
		return errors.New("source local return is pending")
	}
	if session.active.Load() {
		return errors.New("source session is already active")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	motion := session.crossing
	session.crossing = entryMotion{}
	if motion.invalid {
		return ErrCursorEntryState
	}
	session.generation.Add(1)
	session.active.Store(true)
	// The physical gate is still held. The first live click cannot overtake
	// movement observed while the remote backend was preparing its entry.
	if motion.tracking && (motion.dx != 0 || motion.dy != 0) && !session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: motion.dx, DeltaY: motion.dy}) {
		session.active.Store(false)
		return ErrSourceQueueOverflow
	}
	return nil
}

// Retire permanently rejects late activation from the old lease generation.
func (session *SourceSession) Retire() {
	if session == nil {
		return
	}
	session.terminal.Store(true)
	session.Deactivate()
}

func (session *SourceSession) Deactivate() {
	if session == nil {
		return
	}
	session.stateMu.Lock()
	session.active.Store(false)
	session.generation.Add(1)
	session.stateMu.Unlock()
}

func (session *SourceSession) Active() bool {
	if session == nil || session.terminal.Load() {
		return false
	}
	return session.active.Load() && !session.terminal.Load()
}

// Offer does not wait on state transactions. Queue producers still serialize
// ordered/coalesced frames on queueMu. It returns true
// only when the physical event was accepted for the current outbound generation
// and may therefore be suppressed locally.
func (session *SourceSession) Offer(action control.InputAction) bool {
	if session == nil || session.terminal.Load() {
		return false
	}
	generation := session.generation.Load()
	if !session.current(generation) {
		session.observeWheelQueue(action, SourceQueueRejectedInactive)
		return false
	}
	if err := action.Validate(); err != nil {
		session.abort(errors.Join(ErrSourceSession, err))
		session.observeWheelQueue(action, SourceQueueRejectedInvalid)
		return false
	}
	queuedAt := session.now()
	session.queueMu.Lock()
	// A producer may have waited for another queue producer/consumer. Never
	// carry its old action into an activation that completed during that wait.
	if !session.current(generation) {
		session.queueMu.Unlock()
		session.observeWheelQueue(action, SourceQueueRejectedInactive)
		return false
	}
	var stamp uint64
	if session.pause != nil {
		stamp = session.pause.Stamp.Load()
		if action.Kind == control.InputButtonUp && session.suppressedButtons&(1<<action.Code) != 0 {
			session.suppressedButtons &^= 1 << action.Code
			session.queueMu.Unlock()
			return true
		}
		if stamp%2 != 0 || session.suppressedButtons != 0 {
			switch action.Kind {
			case control.InputPointerMove, control.InputWheel, control.InputButtonDown, control.InputButtonUp:
				if action.Kind == control.InputButtonDown {
					session.suppressedButtons |= 1 << action.Code
					if session.pause.Dropped != nil {
						session.pause.Dropped()
					}
				}
				session.queueMu.Unlock()
				return true
			default:
				session.queueMu.Unlock()
				session.abort(ErrSourceSession)
				return false
			}
		}
	}
	if !session.orderedMotion && action.Kind == control.InputPointerMove && session.pendingMove != nil && session.pendingMove.generation == generation {
		pending := session.pendingMove
		if pending.mergeMove(action.DeltaX, action.DeltaY) {
			session.queueMu.Unlock()
			if observer, ok := session.queueObserver.(SourceQueueCoalescedObserver); ok {
				observer.ObserveSourceQueueCoalesced()
			}
			return true
		}
	}
	// Reserve capacity before splitting: no partial frame may be admitted on
	// overload. Each axis retains its total and discrete inputs keep their order.
	count := deltaFrames(action)
	if count <= cap(session.queue)-len(session.queue) {
		var depth int64
		for i := 0; i < count; i++ {
			part := action
			if action.Kind == control.InputPointerMove || action.Kind == control.InputWheel {
				part.DeltaX = max(-control.MaxInputDelta, min(control.MaxInputDelta, action.DeltaX))
				part.DeltaY = max(-control.MaxInputDelta, min(control.MaxInputDelta, action.DeltaY))
				action.DeltaX -= part.DeltaX
				action.DeltaY -= part.DeltaY
			}
			item := &queuedAction{pauseStamp: stamp, generation: generation, action: part, queuedAt: queuedAt}
			if part.Kind == control.InputPointerMove {
				item.move.Store(packQueuedMove(part.DeltaX, part.DeltaY))
			}
			depth = session.queueDepth.Add(1)
			session.queue <- item
			if session.motionWaiting.Load() {
				select {
				case session.motionWake <- struct{}{}:
				default:
				}
			}
			if action.Kind == control.InputPointerMove {
				session.pendingMove = item
			} else {
				session.pendingMove = nil
			}
		}
		session.queueMu.Unlock()
		if session.observer != nil {
			session.observer.ObserveSourceQueueEnqueued(uint64(depth))
		}
		if session.queueObserver != nil {
			session.queueObserver.ObserveSourceQueueEnqueued(uint64(depth))
		}
		session.observeWheelQueue(action, SourceQueueAccepted)
		return true
	} else {
		session.queueMu.Unlock()
		session.abort(ErrSourceQueueOverflow)
		session.observeWheelQueue(action, SourceQueueRejectedOverflow)
		return false
	}
}

func deltaFrames(action control.InputAction) int {
	if action.Kind != control.InputPointerMove && action.Kind != control.InputWheel {
		return 1
	}
	x, y := int64(action.DeltaX), int64(action.DeltaY)
	if x < 0 {
		x = -x
	}
	if y < 0 {
		y = -y
	}
	return int((max(x, y) + control.MaxInputDelta - 1) / control.MaxInputDelta)
}

func (session *SourceSession) observeWheelQueue(action control.InputAction, result SourceQueueOfferResult) {
	if action.Kind == control.InputWheel && session.observer != nil {
		session.observer.ObserveWheelQueue(result)
	}
}

func (session *SourceSession) Abort(cause error) {
	if session == nil {
		return
	}
	if cause == nil {
		cause = ErrSourceSession
	}
	session.abort(cause)
}

func (session *SourceSession) Run(ctx context.Context) error {
	return session.RunWithReady(ctx, nil)
}

func (session *SourceSession) RunWithReady(ctx context.Context, ready func()) error {
	if session == nil || session.sink == nil {
		return errors.New("source session is not initialized")
	}
	if ctx == nil {
		return errors.New("source session context is required")
	}
	if session.terminal.Load() {
		// Retirement can win the scheduling race before this worker starts.
		// A canceled first start owns no native resources and is normal shutdown.
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("source session worker cannot be restarted")
	}
	if !session.started.CompareAndSwap(false, true) {
		return errors.New("source session worker is already running")
	}
	if ready != nil {
		ready()
	}
	defer session.started.Store(false)
	defer session.terminal.Store(true)
	defer session.Deactivate()
	sendCtx, cancelSend := context.WithCancel(ctx)
	defer cancelSend()
	senderDone := make(chan error, 1)
	go func() {
		// Match native capture priority for the lifetime of the FIFO consumer.
		// Finish the thread scope before reporting sender retirement.
		var err error
		RunSourceInputTask(func() { err = session.runSender(sendCtx) })
		senderDone <- err
	}()
	for {
		select {
		case <-ctx.Done():
			// A hook watchdog fences suppression before canceling its owners.
			// Cancellation must not hide that queued failure and skip Fail.
			select {
			case cause := <-session.faults:
				return session.stopSender(ctx, cancelSend, senderDone, cause, true)
			default:
			}
			return session.stopSender(ctx, cancelSend, senderDone, ctx.Err(), session.Active())
		case cause := <-session.faults:
			return session.stopSender(ctx, cancelSend, senderDone, cause, true)
		case cause := <-senderDone:
			if cause == nil {
				cause = errors.New("source sender stopped unexpectedly")
			}
			// The sender can observe cancellation before the owner selects
			// ctx.Done. Preserve the already queued hook fault on either path.
			select {
			case fault := <-session.faults:
				if sourceErrorsOnly(cause, context.Canceled, ctx.Err()) {
					cause = fault
				} else {
					cause = errors.Join(fault, cause)
				}
			default:
			}
			return session.cleanupSession(ctx, nil, nil, cause, true)
		}
	}
}

func (session *SourceSession) runSender(ctx context.Context) error {
	pressure, _ := session.sink.(interface{ MotionPressure() bool })
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case queued := <-session.queue:
			// Keep only the latest unclaimed move open for merging. An edge,
			// wheel, nonmergeable move or cancellation wakes the sender immediately.
			// No coordinator or producer lock is held during the bounded wait.
			if !session.orderedMotion && queued.action.Kind == control.InputPointerMove && pressure != nil && pressure.MotionPressure() && session.current(queued.generation) {
				session.motionWaiting.Store(true)
				if len(session.queue) == 0 {
					const window = 4 * time.Millisecond
					if timer == nil {
						timer = time.NewTimer(window)
					} else {
						timer.Reset(window)
					}
					// A producer can signal for the move we just dequeued.
					// Only following input ends the original window early.
				waitMotion:
					for len(session.queue) == 0 {
						select {
						case <-ctx.Done():
							session.motionWaiting.Store(false)
							return ctx.Err()
						case <-session.motionWake:
						case <-timer.C:
							break waitMotion
						}
					}
				}
				session.motionWaiting.Store(false)
			}
			action, claimed := queued.takeAction()
			if !claimed {
				return ErrSourceSession
			}
			session.queueDepth.Add(-1)
			residence := session.now().Sub(queued.queuedAt)
			if residence < 0 {
				residence = 0
			}
			if session.observer != nil {
				session.observer.ObserveSourceQueueDequeued(residence)
			}
			if session.queueObserver != nil {
				session.queueObserver.ObserveSourceQueueDequeued(residence)
			}
			if !session.current(queued.generation) {
				if session.observer != nil {
					session.observer.ObserveSourceQueueDiscardedStale()
				}
				if session.queueObserver != nil {
					session.queueObserver.ObserveSourceQueueDiscardedStale()
				}
				continue
			}
			if action.Kind == control.InputPointerMove && action.DeltaX == 0 && action.DeltaY == 0 {
				continue
			}
			if session.pause != nil {
				session.pause.Sending.Lock()
			}
			if session.pause != nil && session.pause.Stamp.Load() != queued.pauseStamp {
				session.pause.Sending.Unlock()
				if action.Kind == control.InputPointerMove || action.Kind == control.InputWheel {
					continue
				}
				return ErrSourceSession
			}
			err := session.sink.SendAction(handoff.Offered(ctx, queued.queuedAt), action, func() bool { return session.current(queued.generation) })
			if session.pause != nil {
				session.pause.Sending.Unlock()
			}
			if err != nil {
				if !session.current(queued.generation) && sourceErrorsOnly(err, control.ErrSourceActionDiscarded) {
					if session.observer != nil {
						session.observer.ObserveSourceQueueDiscardedStale()
					}
					if session.queueObserver != nil {
						session.queueObserver.ObserveSourceQueueDiscardedStale()
					}
					continue
				}
				return err
			}
		}
	}
}

func (session *SourceSession) stopSender(
	ctx context.Context,
	cancelSend context.CancelFunc,
	senderDone <-chan error,
	cause error,
	fail bool,
) error {
	return session.cleanupSession(ctx, cancelSend, senderDone, cause, fail)
}

func (session *SourceSession) abort(cause error) {
	// Retire synchronously: a late activation must not race the worker's
	// asynchronous fault handling and resume suppression for this owner.
	session.terminal.Store(true)
	// Active, Offer, current and Activate all honor terminal. Ordinary worker
	// cleanup owns deactivation; a hook must not wait for that worker's mutex.
	if session.faultSent.CompareAndSwap(false, true) {
		select {
		case session.faults <- cause:
		default:
		}
	}
}

func (session *SourceSession) current(generation uint64) bool {
	if session.terminal.Load() {
		return false
	}
	return session.active.Load() && session.generation.Load() == generation && !session.terminal.Load()
}

func (session *SourceSession) cleanupSession(
	ctx context.Context,
	cancelSend context.CancelFunc,
	senderDone <-chan error,
	cause error,
	fail bool,
) error {
	session.Deactivate()
	state := uint32(1) // Cleanup entered; each join is observed independently.
	if senderDone == nil {
		state |= 2 // Caller already consumed the sender's result.
	}
	session.cleanupState.Store(state)
	timeout := session.cleanup
	if timeout <= 0 {
		timeout = SourceCleanupTimeout
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	interruptDone := make(chan error, 1)
	go func() { interruptDone <- session.sink.Interrupt(cause) }()
	if cancelSend != nil {
		cancelSend()
	}

	var interruptErr error
	var senderErr error
	for interruptDone != nil || senderDone != nil {
		select {
		case interruptErr = <-interruptDone:
			interruptDone = nil
			session.cleanupState.Or(4)
		case senderErr = <-senderDone:
			senderDone = nil
			session.cleanupState.Or(2)
			if sourceErrorsOnly(senderErr, context.Canceled, ctx.Err()) {
				senderErr = nil
			}
		case <-cleanupCtx.Done():
			return errors.Join(cause, interruptErr, senderErr, ErrSourceCleanupIncomplete, cleanupCtx.Err())
		}
	}
	if !fail {
		result := errors.Join(cause, interruptErr, senderErr)
		if interruptErr == nil {
			return cleanupresult.Confirm(result)
		}
		return result
	}
	failDone := make(chan error, 1)
	go func() { failDone <- session.sink.Fail(cleanupCtx, cause) }()
	select {
	case failErr := <-failDone:
		result := errors.Join(cause, interruptErr, senderErr, failErr)
		if interruptErr == nil && cleanupresult.OnlyCause(failErr, cause) {
			return cleanupresult.Confirm(result)
		}
		return result
	case <-cleanupCtx.Done():
		return errors.Join(cause, interruptErr, senderErr, ErrSourceCleanupIncomplete, cleanupCtx.Err())
	}
}

// PreserveMotionOrder is configured before capture starts. Only the receiver
// knows monitor bounds and button state at the point of OS injection.
func (s *SourceSession) PreserveMotionOrder() { s.orderedMotion = true }

func (s *SourceSession) SetMotionPause(p *control.MotionPause) { s.pause = p }
