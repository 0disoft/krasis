package peer

import (
	"context"
	"errors"
	"io"
	"runtime/trace"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

type queuedSessionFrame struct {
	frame             transport.Frame
	err               error
	controlReadAt     time.Time
	heartbeatObserved bool
}

var ErrPositionDelay = errors.New("position queue delay exceeded observed baseline")
var ErrInputDispatchBacklog = errors.New("input dispatch backlog exceeded its bounded wait")

const inputDispatchQueueTimeout = 100 * time.Millisecond

// One bounded reader owns wire order and exact active-lease heartbeat admission.
// Dispatch retains input, control, retired-frame validation and all recovery.
// Closing joins the reader; no native operation is detached from its lease.
type inputReadAhead struct {
	path          control.PointerPath
	ctx           context.Context
	frames        chan queuedSessionFrame
	pending       queuedSessionFrame
	hasPending    bool
	batch         [application.MaxPointerMoveBatch]control.InputEnvelope
	done          chan struct{}
	queue         *inputFrameQueue
	preparedCount int
	preparedMove  control.InputAction
}

func startInputReadAhead(ctx context.Context, connection SessionConnection) *inputReadAhead {
	return startInputReadAheadWithHeartbeat(ctx, connection, nil, nil, nil, nil, nil)
}

func startInputReadAheadWithHeartbeat(ctx context.Context, connection SessionConnection, heartbeat func(transport.Frame) (bool, error), stop context.CancelCauseFunc, observer LivenessObserver, pressure *inputPressure, policy *PositionPolicy) *inputReadAhead {
	r := &inputReadAhead{ctx: ctx, frames: make(chan queuedSessionFrame, application.MaxPointerMoveBatch), done: make(chan struct{})}
	if heartbeat != nil {
		r.queue = newPositionQueue(policy)
		r.queue.pressure = pressure
		r.queue.observer, _ = observer.(inputQueueObserver)
	}
	go func() {
		defer close(r.done)
		runNetworkReader(func() {
			defer close(r.frames)
			for {
				readRegion := trace.StartRegion(ctx, "krasis.peer.wire_read")
				frame, err := connection.ReadFrame()
				readRegion.End()
				p := queuedSessionFrame{frame: frame, err: err}
				if err == nil && frame.Kind == transport.MessageHeartbeat && heartbeat != nil {
					p.heartbeatObserved, p.err = heartbeat(frame)
					err = p.err
				}
				if err == nil && frame.Kind == transport.MessageControl {
					// Capture before the bounded channel can block. Dequeue time
					// alone misclassifies dispatch backlog as network wait.
					p.controlReadAt = time.Now()
					traceControlRead(ctx, frame.Payload)
				}
				queueRegion := trace.StartRegion(ctx, "krasis.peer.read_enqueue")
				enqueued := r.enqueue(p, stop)
				queueRegion.End()
				if !enqueued {
					return
				}
				if err != nil {
					return
				}
			}
		})
	}()
	return r
}

// A full bounded FIFO must not silently stop the heartbeat reader for the
// entire native-input budget. Saturation cancels the joined input operation
// with its own explicit cause; it never drops/reorders a key or retries input.
func (r *inputReadAhead) enqueue(p queuedSessionFrame, stop context.CancelCauseFunc) bool {
	if r.queue != nil {
		var item queuedInputFrame
		r.queue.prepare(p, &item)
		if r.queue.push(&item) {
			return true
		}
		timer := time.NewTimer(inputDispatchQueueTimeout)
		defer timer.Stop()
		for {
			select {
			case <-r.queue.space:
				if r.queue.push(&item) {
					return true
				}
			case <-r.ctx.Done():
				return false
			case <-timer.C:
				if stop != nil {
					stop(ErrInputDispatchBacklog)
				}
				return false
			}
		}
	}
	select {
	case r.frames <- p:
		return true
	case <-r.ctx.Done():
		return false
	default:
	}
	if stop == nil {
		select {
		case r.frames <- p:
			return true
		case <-r.ctx.Done():
			return false
		}
	}
	timer := time.NewTimer(inputDispatchQueueTimeout)
	defer timer.Stop()
	select {
	case r.frames <- p:
		return true
	case <-r.ctx.Done():
		return false
	case <-timer.C:
		stop(ErrInputDispatchBacklog)
		return false
	}
}

func (r *inputReadAhead) ReadFrame() (transport.Frame, error) {
	p := r.readFrame()
	return p.frame, p.err
}

func (r *inputReadAhead) readFrame() queuedSessionFrame {
	if r.hasPending {
		r.preparedCount = 0
		p := r.pending
		r.pending, r.hasPending = queuedSessionFrame{}, false
		return p
	}
	if r.queue != nil {
		return r.queuedFrame()
	}
	p, ok := <-r.frames
	if !ok {
		if err := context.Cause(r.ctx); err != nil {
			return queuedSessionFrame{err: err}
		}
		return queuedSessionFrame{err: io.EOF}
	}
	return p
}

// Combine only immediately available adjacent validated pointer frames. Never
// wait for a future move or cross a key, button, wheel, control, heartbeat, error,
// identity change, sequence discontinuity, zero sum or input delta bound.
// Envelopes borrow dispatch-owned storage until the next pointerBatch call.
// runSession consumes them synchronously; the reader goroutine never accesses it.
func (r *inputReadAhead) pointerBatch(first transport.Frame) ([]control.InputEnvelope, control.InputAction) {
	if r.queue != nil && r.preparedCount > 0 {
		return r.batch[:r.preparedCount], r.preparedMove
	}
	if first.Kind != transport.MessageInput {
		return nil, control.InputAction{}
	}
	envelope, move, err := transport.DecodeInputPayloadReusingIdentifiers(first.Payload, r.batch[0])
	if err != nil || move.Kind != control.InputPointerMove {
		return nil, control.InputAction{}
	}
	r.batch[0] = envelope
	envelopes := r.batch[:1]
	for len(envelopes) < application.MaxPointerMoveBatch {
		select {
		case p, ok := <-r.frames:
			if !ok {
				return envelopes, move
			}
			if p.err != nil || p.frame.Kind != transport.MessageInput {
				r.pending, r.hasPending = p, true
				return envelopes, move
			}
			last := envelopes[len(envelopes)-1]
			next, action, err := transport.DecodeInputPayloadReusingIdentifiers(p.frame.Payload, last)
			dx, dy := int64(move.DeltaX)+int64(action.DeltaX), int64(move.DeltaY)+int64(action.DeltaY)
			if err != nil || action.Kind != control.InputPointerMove || next.SessionID != last.SessionID || next.Epoch != last.Epoch || last.Sequence == ^uint64(0) || next.Sequence != last.Sequence+1 || dx < -control.MaxInputDelta || dx > control.MaxInputDelta || dy < -control.MaxInputDelta || dy > control.MaxInputDelta || dx == 0 && dy == 0 {
				r.pending, r.hasPending = p, true
				return envelopes, move
			}
			envelopes = append(envelopes, next)
			move.DeltaX, move.DeltaY = int32(dx), int32(dy)
		default:
			return envelopes, move
		}
	}
	return envelopes, move
}
