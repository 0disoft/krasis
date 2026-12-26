package transport

import (
	"context"
	"encoding/binary"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

// Slots count native placement candidates, not individual deltas. Each
// candidate covers at most motionWindow original positions. Only the motion
// writer waits here; the release channel and primary writer own no slots.
const (
	motionSlots    = 16
	shadowReceipts = 16
	steadySlots    = 8
	busySlots      = 3
)

func motionResult(data []byte) InputV4Result {
	span := extentOf(data)
	r := InputV4Result{Entry: span.entry, Path: binary.BigEndian.Uint64(data[25:]), Event: binary.BigEndian.Uint64(data[33:]), First: span.first, Last: span.last}
	copy(r.Binding[:], data[1:17])
	return r
}

func (r *InputV4Result) extend(next InputV4Result) bool {
	if next.Binding != r.Binding || next.Entry != r.Entry || next.Path != r.Path || next.Event != r.Event || next.First != r.Last+1 {
		return false
	}
	r.Last = next.Last
	return true
}

func (r InputV4Result) settled(applied bool) InputV4Result {
	if !applied {
		r.Outcome = InputCancel
		return r
	}
	r.Credit = uint16(r.Last - r.First + 1)
	r.Outcome = InputApplied
	if r.Credit > 1 {
		r.Outcome = InputReplaced
	}
	return r
}

type receivedMotion struct {
	result InputV4Result
	first  control.InputEnvelope
}

// One authenticated reader publishes exact wire boundaries. The ordered
// dispatcher consumes them only after the native placement has returned.
func (c *PeerConnection) StartMotionReceipts(parent context.Context) (func(context.Context, control.PointerPath, bool) error, func()) {
	// Never make native placement wait for TLS. Count queued receipts in
	// the same fixed window as sent paths. On failure, retire the entire
	// generation rather than dropping or retrying an acknowledgement.
	type reply struct {
		result  InputV4Result
		settled chan error
	}
	var fences <-chan InputV4Result
	if c.pause != nil {
		fences = c.pause.fence
	}
	replies := make(chan reply, motionSlots)
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	if c.pause != nil && c.pause.end != nil {
		c.pause.end.flush = func(call context.Context) error {
			item := reply{settled: make(chan error, 1)}
			select {
			case <-call.Done():
				return call.Err()
			case <-done:
				return ErrInvalidFrame
			case replies <- item:
			}
			select {
			case <-call.Done():
				return call.Err()
			case <-done:
				return ErrInvalidFrame
			case err := <-item.settled:
				return err
			}
		}
	}
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case first := <-fences:
				if err := c.pause.sendFence(first); err != nil {
					c.Close()
					return
				}
			case item := <-replies:
				result := item.result
				if result.Outcome == 0 && item.settled != nil {
					item.settled <- nil
					continue
				}
				f, err := result.Frame()
				if err == nil {
					err = c.writeFrameContext(ctx, f, &result)
				}
				if item.settled != nil {
					item.settled <- err
				}
				if err != nil {
					if ctx.Err() == nil {
						c.Close()
					}
					return
				}
			}
		}
	}()
	settle := func(call context.Context, p control.PointerPath, applied bool) error {
		r, err := c.motionReceipt(p, applied)
		if err != nil {
			return err
		}
		item := reply{result: r}
		if c.pause.Receiving() {
			item.settled = make(chan error, 1)
		}
		select {
		case <-call.Done():
			return call.Err()
		case <-done:
			return ErrInvalidFrame
		case replies <- item:
			if item.settled == nil {
				return nil
			}
			select {
			case <-call.Done():
				return call.Err()
			case <-done:
				return ErrInvalidFrame
			case err := <-item.settled:
				return err
			}
		default:
			return ErrInvalidFrame
		}
	}
	return settle, func() { cancel(); <-done }
}

func (c *PeerConnection) motionReceipt(p control.PointerPath, applied bool) (InputV4Result, error) {
	if p.Count() == 0 || c.receipts == nil {
		return InputV4Result{}, ErrInvalidFrame
	}
	var r InputV4Result
	for n := 0; n < p.Count(); {
		select {
		case m := <-c.receipts:
			if m.first != p.Envelope(n) {
				return InputV4Result{}, ErrInvalidFrame
			}
			if n == 0 {
				r = m.result
			} else if !r.extend(m.result) {
				return InputV4Result{}, ErrInvalidFrame
			}
			n += int(m.result.Last - m.result.First + 1)
			if n > p.Count() {
				return InputV4Result{}, ErrInvalidFrame
			}
		default:
			return InputV4Result{}, ErrInvalidFrame
		}
	}
	return r.settled(applied), nil
}

type sentMotion struct {
	start  bool // first movement after a primary control or input barrier
	data   []byte
	result InputV4Result
	at     time.Time
}

type motionCredits struct {
	gate          *control.MotionPause
	mu            sync.Mutex
	pending       [motionSlots]sentMotion
	head, size    int
	wake          chan struct{}
	samples       uint64
	retired       uint64
	confirmed     uint64
	target, quiet int
}

func newMotionCredits() *motionCredits {
	return &motionCredits{wake: make(chan struct{}, 1), target: steadySlots}
}

func (c *motionCredits) record(data []byte, now time.Time, start bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.size >= motionSlots {
		return ErrInvalidFrame
	}
	c.pending[(c.head+c.size)%motionSlots] = sentMotion{start: start, data: data, result: motionResult(data), at: now}
	c.size++
	return nil
}

// A receipt can cover multiple whole sends merged by the receiver FIFO.
// Never accept a partial packet, a replay or a peer-selected credit count.
func (c *motionCredits) accept(f Frame, now time.Time) error {
	if len(f.Payload) != resultV4Size {
		return ErrInvalidFrame
	}
	last := binary.BigEndian.Uint64(f.Payload[51:])
	c.mu.Lock()
	defer c.mu.Unlock()
	var r InputV4Result
	for i := 0; i < c.size; i++ {
		m := c.pending[(c.head+i)%motionSlots]
		if now.Sub(m.at) >= FrameWriteTimeout {
			return ErrInvalidFrame
		}
		if i == 0 {
			r = m.result
		} else if !r.extend(m.result) {
			return ErrInvalidFrame
		}
		if r.Last < last {
			continue
		}
		if r.Last != last {
			return ErrInvalidFrame
		}
		if r.settled(false).Check(f) == nil {
			// A locally retired lease drains already-sent envelopes. Forget
			// this range without counting a placement or earning credits.
			// Drain the remaining old tail one packet at a time.
			if c.gate.Paused() {
				c.confirmed = r.Last
			} else {
				c.retired = r.Entry
			}
		} else if r.Entry <= c.retired || r.settled(true).Check(f) != nil {
			return ErrInvalidFrame
		} else {
			// Observe first, then bound outstanding placements. A combined receipt
			// indicates receiver backlog. Require a quiet streak before growing.
			c.confirmed = r.Last
			c.samples++
			if i > 0 || c.size >= steadySlots {
				c.target, c.quiet = busySlots, 0
			} else if c.target < steadySlots {
				c.quiet++
				if c.quiet >= shadowReceipts {
					c.target, c.quiet = steadySlots, 0
				}
			}
		}
		for n := 0; n <= i; n++ {
			c.pending[(c.head+n)%motionSlots] = sentMotion{}
		}
		c.head = (c.head + i + 1) % motionSlots
		c.size -= i + 1
		select {
		case c.wake <- struct{}{}:
		default:
		}
		return nil
	}
	return ErrInvalidFrame
}

func (c *motionCredits) budget() (bool, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.size == 0 {
		return true, time.Time{}
	}
	limit := c.target
	if c.samples < shadowReceipts {
		limit = motionSlots
	}
	if c.pending[c.head].result.Entry <= c.retired {
		limit = 1
	}
	return c.size < limit, c.pending[c.head].at.Add(FrameWriteTimeout)
}

// While waiting, leave the unsent suffix in the bounded queue. Drain and
// pack it only on admission so a stale partial batch is never frozen.
func (w *motionWriter) awaitMotion(pending *motionPacket, timer *time.Timer) bool {
	for {
		allowed, deadline := w.credits.budget()
		var timeout <-chan time.Time
		if !deadline.IsZero() {
			if time.Until(deadline) <= 0 {
				if _, current := w.credits.budget(); current != deadline {
					continue
				}
				w.interrupt()
				return false
			}
			timer.Reset(time.Until(deadline))
			timeout = timer.C
		}
		var input <-chan motionPacket
		if allowed {
			if pending.data != nil {
				return true
			}
			input = w.queue
		}
		select {
		case <-w.stop:
			return false
		case <-timeout:
		case <-w.credits.wake:
		case *pending = <-input:
			return true
		}
	}
}
