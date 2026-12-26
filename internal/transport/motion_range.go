package transport

import (
	"bytes"
	"context"
	"encoding/binary"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

// MessageMotionRange is local only. The wire still uses MessageInput.
// A range replaces unclaimed motion records, never already written TLS bytes.
const MessageMotionRange MessageKind = 249
const motionWindow = 64

type motionPacket struct {
	data  []byte
	start bool
}

type motionWriter struct {
	repair     *pathRepair
	credits    *motionCredits
	interrupt  func() error
	queue      chan motionPacket
	stop, done chan struct{}
	// Only accessed under the primary write gate.
	contiguous bool
}

// The first 73 bytes are the final move's v4 header with an extended
// coverage interval. After the final native payload come the preceding
// signed (dx,dy) pairs in order. Their envelopes are implicit and contiguous.
func packMotion(packets []motionPacket) []byte {
	last := packets[len(packets)-1].data
	if len(packets) == 1 {
		return last
	}
	out := make([]byte, len(last)+8*(len(packets)-1))
	copy(out, last)
	copy(out[49:73], packets[0].data[49:73])
	for i, p := range packets[:len(packets)-1] {
		copy(out[len(last)+8*i:], p.data[inputV4Header+16:inputV4Header+24])
	}
	return out
}

func (w *motionWriter) offer(ctx context.Context, data []byte, entryChanged bool) error {
	p := motionPacket{data: data, start: entryChanged || !w.contiguous}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-w.done:
		return ErrInvalidFrame
	case w.queue <- p:
		w.contiguous = true
		return nil
	}
}

// A single owner drains only immediately available moves. Never wait for
// another sample or cross a control, drag, wheel, key or lease boundary.
func (w *motionWriter) run(send func([]byte) error) {
	defer close(w.done)
	var timer *time.Timer
	if w.credits != nil {
		timer = time.NewTimer(FrameWriteTimeout)
		defer timer.Stop()
	}
	var pending motionPacket
	for {
		if w.credits != nil && !w.awaitMotion(&pending, timer) {
			return
		}
		if pending.data == nil {
			select {
			case <-w.stop:
				return
			case pending = <-w.queue:
			}
		}
		var batch [motionWindow]motionPacket
		batch[0] = pending
		pending = motionPacket{}
		n := 1
	drain:
		for n < len(batch) {
			select {
			case <-w.stop:
				return
			case p := <-w.queue:
				if p.start {
					pending = p
					break drain
				}
				batch[n] = p
				n++
			default:
				break drain
			}
		}
		data := packMotion(batch[:n])
		if w.sendBatch(data, batch[0].start, send) != nil {
			return
		}
	}
}

func (w *motionWriter) sendBatch(data []byte, start bool, send func([]byte) error) error {
	if w.repair != nil {
		w.repair.mu.Lock()
		defer w.repair.mu.Unlock()
		if err := w.repair.ctx.Err(); err != nil {
			return err
		}
		binary.BigEndian.PutUint64(data[25:], w.repair.generation)
	}
	if w.credits != nil && w.credits.record(data, time.Now(), start) != nil {
		w.interrupt()
		return ErrInvalidFrame
	}
	return send(data)
}

// Decode against a copy. The caller must also account for all corresponding
// primary markers before committing this state.
func (s *inputV4Stream) unpackMotion(data []byte) (Frame, int, error) {
	if len(data) < inputV4Header+inputPayloadHeaderSize {
		return Frame{}, 0, ErrInvalidFrame
	}
	body := data[inputV4Header:]
	size := inputPayloadHeaderSize + int(body[24]) + int(body[25])
	extra := len(body) - size
	if extra < 0 || extra%8 != 0 || extra/8 >= motionWindow {
		return Frame{}, 0, ErrInvalidFrame
	}
	n := 1 + extra/8
	if n == 1 {
		prev := s.position
		next := *s
		raw, err := next.decode(data)
		if err != nil || next.position == prev {
			return Frame{}, 0, ErrInvalidFrame
		}
		*s = next
		return Frame{Kind: MessageInput, Payload: raw}, 1, nil
	}
	for i := size; i < len(body); i += 8 {
		if binary.BigEndian.Uint64(body[i:]) == 0 {
			return Frame{}, 0, ErrInvalidFrame
		}
	}
	// Reconstruct the first envelope to check session, entry and path base.
	raw := bytes.Clone(body[:size])
	seq := binary.BigEndian.Uint64(raw[4:])
	if seq < uint64(n) || s.position > ^uint64(0)-uint64(n) {
		return Frame{}, 0, ErrInvalidFrame
	}
	binary.BigEndian.PutUint64(raw[4:], seq-uint64(n-1))
	var header [inputV4Header]byte
	next, err := s.next(raw, header[:])
	if err != nil || next.position != s.position+1 {
		return Frame{}, 0, ErrInvalidFrame
	}
	next.sequence = seq
	next.position += uint64(n - 1)
	binary.BigEndian.PutUint64(header[41:], next.position)
	if !bytes.Equal(header[:], data[:inputV4Header]) {
		return Frame{}, 0, ErrInvalidFrame
	}
	*s = next
	return Frame{Kind: MessageMotionRange, Payload: body}, n, nil
}

// MotionPath uses the destination's local, reviewed monitor geometry.
// Clamping each signed step preserves reversals at screen edges.
func MotionPath(f Frame, rect control.MonitorRect) (control.PointerPath, error) {
	var path control.PointerPath
	b := f.Payload
	if f.Kind != MessageMotionRange || len(b) < inputPayloadHeaderSize {
		return path, ErrInvalidFrame
	}
	size := inputPayloadHeaderSize + int(b[24]) + int(b[25])
	extra := len(b) - size
	if extra <= 0 || extra%8 != 0 || extra/8 >= motionWindow {
		return path, ErrInvalidFrame
	}
	e, last, err := DecodeInputPayload(b[:size])
	if err != nil || last.Kind != control.InputPointerMove || e.Sequence <= uint64(extra/8) {
		return path, ErrInvalidFrame
	}
	e.Sequence -= uint64(extra / 8)
	for i := size; i < len(b); i += 8 {
		a := control.InputAction{Kind: control.InputPointerMove, DeltaX: int32(binary.BigEndian.Uint32(b[i:])), DeltaY: int32(binary.BigEndian.Uint32(b[i+4:]))}
		if !path.Append(rect, e, a) {
			return control.PointerPath{}, ErrInvalidFrame
		}
		e.Sequence++
	}
	if !path.Append(rect, e, last) {
		return control.PointerPath{}, ErrInvalidFrame
	}
	return path, nil
}

func (c *PeerConnection) readMotionRange(f Frame) (Frame, error) {
	next := *c.inputIn
	local, n, err := next.unpackMotion(f.Payload)
	if err != nil {
		return Frame{}, err
	}
	if n > 1 {
		if err = c.connection.SetReadDeadline(time.Now().Add(FrameWriteTimeout)); err != nil {
			return Frame{}, err
		}
		for i := 1; i < n; i++ {
			marker, e := c.readPrimary()
			if e != nil {
				return Frame{}, e
			}
			if marker.Kind != MessageInput || len(marker.Payload) != 1 || marker.Payload[0] != 4 {
				return Frame{}, ErrInvalidFrame
			}
		}
		if err = c.connection.SetReadDeadline(time.Time{}); err != nil {
			return Frame{}, err
		}
	}
	if c.receipts != nil {
		first := control.InputEnvelope{SessionID: next.session, Epoch: next.epoch, Sequence: next.sequence - uint64(n) + 1}
		select {
		case c.receipts <- receivedMotion{motionResult(f.Payload), first}:
		default:
			return Frame{}, ErrInvalidFrame
		}
	}
	if c.entry.every {
		c.entry.receivedRange = extentOf(f.Payload)
	}
	*c.inputIn = next
	return local, nil
}
