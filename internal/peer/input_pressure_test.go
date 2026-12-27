package peer

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

type stalledPointer struct {
	inputPort
	distance int32
	pairs    int
	held     bool
}

func (p *stalledPointer) Move(ctx context.Context, x, y int32) error {
	if p.distance == 0 {
		select {
		case <-time.After(350 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if p.held || y != 0 {
		return errors.New("motion crossed key edge")
	}
	p.distance += x
	return nil
}
func (p *stalledPointer) Press(_ context.Context, k control.PressedToken) error {
	if p.held || k.Code != 30 || p.distance != int32(p.pairs+1)*50 {
		return errors.New("key press reordered")
	}
	p.held = true
	return nil
}
func (p *stalledPointer) Release(_ context.Context, k control.PressedToken) error {
	if !p.held || k.Code != 30 {
		return errors.New("unmatched release")
	}
	p.held = false
	p.pairs++
	return nil
}

func TestMixedInputSurvivesTransientReceiverStall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		port := &stalledPointer{}
		r, err := application.NewSessionRuntime(effectExecutor{}, port)
		if err != nil {
			t.Fatal(err)
		}
		_, err = r.GrantInbound(t.Context(), control.Event{Kind: control.EventInboundLeaseGranted, SessionID: "s", LeaseID: "l"}, "e", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		conn := &scriptedConnection{}
		add := func(a control.InputAction) {
			payload, err := transport.EncodeInputPayload(control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: uint64(len(conn.frames) + 1)}, a)
			if err != nil {
				t.Fatal(err)
			}
			conn.frames = append(conn.frames, transport.Frame{Kind: transport.MessageInput, Payload: payload})
		}
		for range 40 {
			for range 50 {
				add(control.InputAction{Kind: control.InputPointerMove, DeltaX: 1})
			}
			add(control.InputAction{Kind: control.InputKeyDown, Code: 30})
			add(control.InputAction{Kind: control.InputKeyUp, Code: 30})
		}
		err = runSession(t.Context(), conn, nil, r, nil, nil, time.Now, 2*time.Second, nil)
		if !errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, ErrInputDispatchBacklog) || port.pairs != 40 || port.held || port.distance != 2000 || r.Snapshot().PressedCount != 0 {
			t.Fatalf("moves=%d pairs=%d held=%t err=%v", port.distance, port.pairs, port.held, err)
		}
	})
}

type flowWriter struct{ recordingFrameWriter }

func (*flowWriter) SupportsInputPressure() bool { return true }

func TestPressurePulseRequiresCurrentLeaseAndExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		from, _ := newInboundRuntime(t)
		to := newOutboundRuntime(t)
		if _, err := to.GrantOutbound(ctx, "session-1", "lease-1", "epoch-1", time.Unix(100, 0)); err != nil {
			t.Fatal(err)
		}
		writer := &flowWriter{}
		c := testWriteCoordinator(t, writer)
		q := newInputFrameQueue()
		q.pressure = c.pressure
		for range pressureDepth {
			q.push(&queuedInputFrame{})
		}
		remote := testWriteCoordinator(t, &flowWriter{})
		sink, err := NewOutboundActionSink(remote, to, &recordingCloser{})
		if err != nil {
			t.Fatal(err)
		}
		now := fixedClock(time.Unix(101, 0))
		lane := heartbeatReadLane(ctx, to, now, 3*time.Second, nil, remote.pressure)
		send := func(busy bool) {
			if pulse, err := PulseLiveness(ctx, c, from, now, 3*time.Second); err != nil || !pulse.Sent {
				t.Fatal(pulse, err)
			}
			frame := writer.frames[len(writer.frames)-1]
			if accepted, err := lane(frame); err != nil || !accepted || sink.MotionPressure() != busy {
				t.Fatal("unexpected pacing", accepted, err, busy)
			}
		}
		wrong, _ := transport.EncodeHeartbeatPayload("other")
		transport.MarkInputPressure(wrong)
		if ok, _ := lane(transport.Frame{Kind: transport.MessageHeartbeat, Payload: wrong}); ok || sink.MotionPressure() {
			t.Fatal("foreign session slowed source")
		}
		send(true)
		time.Sleep(500 * time.Millisecond)
		if sink.MotionPressure() {
			t.Fatal("stale hint retained")
		}
		send(true)
		for range pressureDepth / 2 {
			q.pop()
		}
		send(false)
	})
}

func TestPackedMotionPreservesZeroSumAndDiscreteBarriers(t *testing.T) {
	q := newInputFrameQueue()
	// Wrap the ring before packing and exercise zero-sum split dispatch.
	for range 63 {
		q.push(&queuedInputFrame{})
		q.pop()
	}
	for range pressureDepth - 1 {
		q.push(&queuedInputFrame{})
	}
	actions := []control.InputAction{
		{Kind: control.InputPointerMove, DeltaX: 3}, {Kind: control.InputPointerMove, DeltaX: -3},
		{Kind: control.InputButtonDown, Code: 1}, {Kind: control.InputButtonUp, Code: 1},
		{Kind: control.InputPointerMove, DeltaY: 7}, {Kind: control.InputWheel, DeltaY: 120},
		{Kind: control.InputPointerMove, DeltaX: 8},
	}
	for i, a := range actions {
		payload, err := transport.EncodeInputPayload(control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: uint64(i + 1)}, a)
		if err != nil || !q.tryEnqueue(queuedSessionFrame{frame: transport.Frame{Kind: transport.MessageInput, Payload: payload}}) {
			t.Fatal(i, err)
		}
	}
	if q.size != pressureDepth+2 {
		t.Fatal("unexpected slot usage", q.size)
	}
	for range pressureDepth - 1 {
		q.pop()
	}
	r := &inputReadAhead{ctx: t.Context(), queue: q}
	for i, want := range actions {
		frame := r.readFrame().frame
		env, action, err := transport.DecodeInputPayload(frame.Payload)
		if moves, move := r.pointerBatch(frame); len(moves) != 0 {
			if len(moves) != 1 {
				t.Fatal("crossed edge")
			}
			env, action = moves[0], move
		}
		if err != nil || env.Sequence != uint64(i+1) || action != want {
			t.Fatal(i, env, action, err)
		}
	}
	if q.size != 0 {
		t.Fatal("leftover frames")
	}
}

func TestStalledQueueKeepsClickAndKeyPairsInOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newInputFrameQueue()
		// The second pass reuses the same ring slot after draining its tail.
		for range 2 {
			checkPackedPairs(t, q)
		}
	})
}

func checkPackedPairs(t *testing.T, q *inputFrameQueue) {
	t.Helper()
	probe := &inputDelayProbe{}
	q.observer = probe
	// A blocked receiver may accumulate a click and a key pair after
	// the same mouse run. Keep the final slot bounded and lossless.
	for range len(q.entries) - 1 {
		if !q.push(&queuedInputFrame{}) {
			t.Fatal("setup")
		}
	}
	actions := []control.InputAction{
		{Kind: control.InputPointerMove, DeltaX: 1},
		{Kind: control.InputButtonDown, Code: 1},
		{Kind: control.InputButtonUp, Code: 1},
		{Kind: control.InputKeyDown, Code: 30},
		{Kind: control.InputKeyUp, Code: 30},
		{Kind: control.InputWheel, DeltaY: 120},
	}
	for i, a := range actions {
		data, err := transport.EncodeInputPayload(control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: uint64(i + 1)}, a)
		if err != nil {
			t.Fatal(err)
		}
		ok := q.tryEnqueue(queuedSessionFrame{frame: transport.Frame{Kind: transport.MessageInput, Payload: data}})
		time.Sleep(time.Millisecond)
		if ok != (i < 5) {
			t.Fatalf("frame %d accepted=%t", i+1, ok)
		}
	}
	for range len(q.entries) - 1 {
		q.pop()
	}
	for i, want := range actions[:5] {
		item, ok := q.pop()
		env, got, err := transport.DecodeInputPayload(item.frame.Payload)
		if !ok || err != nil || got != want || env.Sequence != uint64(i+1) {
			t.Fatal(i, ok, env, got, err)
		}
	}
	if len(probe.delays) != 5 {
		t.Fatal(probe.delays)
	}
	for i, delay := range probe.delays {
		if delay != time.Duration(6-i)*time.Millisecond {
			t.Fatal(i, delay)
		}
	}
	if q.size != 0 {
		t.Fatal(q.size)
	}
}
