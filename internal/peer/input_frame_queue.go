package peer

import (
	"context"
	"io"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

// Called under the queue lock. Implementations must only update counters.
type inputQueueObserver interface {
	ObserveInputQueueDepth(int)
	ObserveInputQueueWait(time.Duration)
}

type PositionPolicy struct {
	StrictResult func(int, application.InputDisposition)
	Pause        *transport.MotionPause

	Recover func(context.Context, control.InputStream) error
	Settle  func(context.Context, control.PointerPath, bool) error
	Rect    control.MonitorRect
	Enabled bool
	// Counter-only callback under the queue lock.
	Replaced    func()
	ObserveWait func(time.Duration) bool
}
type queuedInputFrame struct {
	path     control.PointerPath
	drag     bool
	queuedAt time.Time
	queuedSessionFrame
	first     control.InputEnvelope
	move      control.InputAction
	lastFrame transport.Frame
	lastMove  control.InputAction
	count     int
}

// At pressure a movement slot can also retain a click pair and a key
// pair. They still dispatch separately in wire order. A packed edge ends
// motion coalescing even when the net movement is zero.
const pressureDepth = 16

type inputTail struct {
	frames      [4]transport.Frame
	at          [4]time.Time
	head, count int
}

// Short memory-only ownership: the wire reader appends; dispatch pops.
// Strict drags keep individual frames. A position run holds only a bounded
// transform and the first envelope, regardless of its length.
// No native call, peer write or runtime transition executes under this mutex.
type inputFrameQueue struct {
	policy       *PositionPolicy
	buttonMask   uint8
	buttonEpoch  control.InputEnvelope
	observer     inputQueueObserver
	pressure     *inputPressure
	tails        []inputTail
	mu           sync.Mutex
	entries      []queuedInputFrame
	head, size   int
	ready, space chan struct{}
	decodeHint   control.InputEnvelope // Sole wire reader owns the decoding hint.
}

func newInputFrameQueue() *inputFrameQueue {
	return newPositionQueue(nil)
}
func newPositionQueue(policy *PositionPolicy) *inputFrameQueue {
	size := application.MaxPointerMoveBatch
	if policy != nil {
		// 200ms at 4kHz plus control frames. Preserve a hard backpressure
		// bound even for a drag, where no movement may be discarded.
		size = 1024
	}
	// Position and shadow queues never pack discrete frames.
	var tails []inputTail
	if policy == nil {
		tails = make([]inputTail, size)
	}
	return &inputFrameQueue{policy: policy, entries: make([]queuedInputFrame, size), tails: tails, ready: make(chan struct{}, 1), space: make(chan struct{}, 1)}
}

// The reader prepares one zero-valued item on its stack. Only a new
// queue entry requires a full frame copy under the queue lock.
func (q *inputFrameQueue) prepare(p queuedSessionFrame, item *queuedInputFrame) {
	item.queuedSessionFrame = p
	if p.err == nil && p.frame.Kind == transport.MessageMotionRange {
		if q.policy == nil || !q.policy.Enabled {
			item.err = transport.ErrInvalidFrame
			return
		}
		path, err := transport.MotionPath(p.frame, q.policy.Rect)
		if err != nil {
			item.err = err
			return
		}
		first := path.Envelope(0)
		if q.buttonMask != 0 && q.buttonEpoch.SessionID == first.SessionID && q.buttonEpoch.Epoch == first.Epoch {
			item.err = transport.ErrInvalidFrame
			return
		}
		q.buttonEpoch, q.buttonMask = first, 0
		item.first, item.path, item.count = first, path, path.Count()
		item.frame = transport.Frame{Kind: transport.MessageInput}
		return
	}
	if p.err == nil && p.frame.Kind == transport.MessageInput {
		envelope, move, err := transport.DecodeInputPayloadReusingIdentifiers(p.frame.Payload, q.decodeHint)
		if err == nil {
			item.first = envelope
			if q.policy != nil {
				if envelope.Epoch != q.buttonEpoch.Epoch || envelope.SessionID != q.buttonEpoch.SessionID {
					q.buttonMask = 0
					q.buttonEpoch = envelope
				}
				switch move.Kind {
				case control.InputButtonDown:
					q.buttonMask |= 1 << move.Code
				case control.InputButtonUp:
					q.buttonMask &^= 1 << move.Code
				case control.InputPointerMove:
					item.drag = q.buttonMask != 0
					if !item.drag && q.policy.Enabled && !item.path.Append(q.policy.Rect, envelope, move) {
						item.err = control.ErrInvalidInputAction
						return
					}
				}
			}
			if move.Kind != control.InputPointerMove {
				return
			}
			q.decodeHint = envelope
			item.move, item.lastFrame, item.lastMove, item.count = move, p.frame, move, 1
		}
	}
}

// The same-session sequence check covers both the compacted moves and
// every retained edge. Once a tail exists, no later move may join the run.
func (q *inputFrameQueue) appendLast(item *queuedInputFrame) bool {
	if q.size == 0 || item.first.SessionID == "" {
		return false
	}
	i := (q.head + q.size - 1) % len(q.entries)
	last := &q.entries[i]
	offset := uint64(last.count)
	if q.policy == nil {
		offset += uint64(q.tails[i].count)
	}
	if last.count == 0 || last.first.SessionID != item.first.SessionID || last.first.Epoch != item.first.Epoch ||
		last.first.Sequence > ^uint64(0)-offset || item.first.Sequence != last.first.Sequence+offset {
		return false
	}
	if q.policy != nil && q.policy.Enabled {
		if item.drag || last.drag {
			return false
		}
		if q.policy.Settle != nil {
			if !last.path.Concat(item.path) {
				return false
			}
		} else if item.count != 1 || !last.path.Append(q.policy.Rect, item.first, item.move) {
			return false
		}
		last.count += item.count
		if q.policy.Replaced != nil {
			q.policy.Replaced()
		}
		return true
	}
	if q.policy != nil {
		// Shadow mode observes only moves that can actually enter the FIFO.
		// Repeated attempts while the queue is full must not inflate the count.
		if q.size < len(q.entries) && !last.drag && !item.drag && item.count == 1 && q.policy.Replaced != nil {
			q.policy.Replaced()
		}
		return false
	}
	tail := &q.tails[i]
	if item.count == 0 {
		if q.size < pressureDepth || tail.count == len(tail.frames) {
			return false
		}
		tail.frames[tail.count] = item.frame
		if q.observer != nil {
			tail.at[tail.count] = time.Now()
		}
		tail.count++
		return true
	}
	if tail.count != 0 || last.count >= application.MaxPointerMoveBatch {
		return false
	}
	dx, dy := int64(last.move.DeltaX)+int64(item.move.DeltaX), int64(last.move.DeltaY)+int64(item.move.DeltaY)
	if dx < -control.MaxInputDelta || dx > control.MaxInputDelta || dy < -control.MaxInputDelta || dy > control.MaxInputDelta {
		return false
	}
	last.count++
	last.move.DeltaX, last.move.DeltaY = int32(dx), int32(dy)
	last.lastFrame, last.lastMove = item.frame, item.move
	return true
}

func (q *inputFrameQueue) push(item *queuedInputFrame) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.appendLast(item) {
		return true
	}
	if q.size == len(q.entries) {
		return false
	}
	if q.observer != nil || q.policy != nil {
		item.queuedAt = time.Now()
	}
	if q.observer != nil {
		q.observer.ObserveInputQueueDepth(q.size + 1)
	}
	q.entries[(q.head+q.size)%len(q.entries)] = *item
	q.size++
	if q.pressure != nil && q.size >= pressureDepth {
		q.pressure.busy.Store(true)
	}
	select {
	case q.ready <- struct{}{}:
	default:
	}
	return true
}

func (q *inputFrameQueue) pop() (queuedInputFrame, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.size == 0 {
		return queuedInputFrame{}, false
	}
	item := q.entries[q.head]
	if q.policy != nil && q.policy.ObserveWait != nil && item.count > 0 && !item.drag && q.policy.ObserveWait(time.Since(item.queuedAt)) {
		item.err = ErrPositionDelay
	}
	if q.observer != nil {
		wait := time.Since(item.queuedAt)
		q.observer.ObserveInputQueueWait(wait)
		// Heartbeats and control frames share this FIFO. Only input
		// residence is evidence for the user-facing delay indicator.
		if item.err == nil && item.frame.Kind == transport.MessageInput {
			if observer, ok := q.observer.(interface{ ObserveQueuedInputDelay(time.Duration) }); ok {
				observer.ObserveQueuedInputDelay(wait)
			}
		}
	}
	if q.policy == nil && q.tails[q.head].count > 0 {
		tail := &q.tails[q.head]
		// Once the movement leaves, this slot cannot accept more edges.
		j := tail.head
		q.entries[q.head] = queuedInputFrame{queuedAt: tail.at[j], queuedSessionFrame: queuedSessionFrame{frame: tail.frames[j]}}
		tail.frames[j], tail.at[j] = transport.Frame{}, time.Time{}
		tail.head++
		tail.count--
		if tail.count == 0 {
			tail.head = 0
		}
		return item, true
	}
	q.entries[q.head] = queuedInputFrame{}
	q.head, q.size = (q.head+1)%len(q.entries), q.size-1
	if q.pressure != nil && q.size <= pressureDepth/2 {
		q.pressure.busy.Store(false)
	}
	select {
	case q.space <- struct{}{}:
	default:
	}
	return item, true
}

func (r *inputReadAhead) queuedFrame() queuedSessionFrame {
	for {
		if err := context.Cause(r.ctx); err != nil {
			return queuedSessionFrame{err: err}
		}
		if item, ok := r.queue.pop(); ok {
			return r.prepareQueuedFrame(item)
		}
		select {
		case <-r.queue.ready:
		case <-r.ctx.Done():
		case <-r.done:
			if item, ok := r.queue.pop(); ok {
				return r.prepareQueuedFrame(item)
			}
			return queuedSessionFrame{err: io.EOF}
		}
	}
}

func (r *inputReadAhead) prepareQueuedFrame(item queuedInputFrame) queuedSessionFrame {
	r.path = item.path
	if item.path.Count() != 0 {
		r.preparedCount = 0
		return item.queuedSessionFrame
	}
	r.preparedCount, r.preparedMove = item.count, item.move
	// A zero-sum run is represented by two nonzero moves, preserving
	// all sequences without submitting an invalid zero-delta action.
	if item.count > 1 && item.move.DeltaX == 0 && item.move.DeltaY == 0 {
		r.preparedCount--
		r.preparedMove.DeltaX, r.preparedMove.DeltaY = -item.lastMove.DeltaX, -item.lastMove.DeltaY
		r.pending, r.hasPending = queuedSessionFrame{frame: item.lastFrame}, true
	}
	for i := 0; i < r.preparedCount; i++ {
		r.batch[i] = item.first
		r.batch[i].Sequence += uint64(i)
	}
	return item.queuedSessionFrame
}
