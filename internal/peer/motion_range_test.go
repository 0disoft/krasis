package peer

import (
	"encoding/binary"
	"testing"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

func TestMotionRangeDispatch(t *testing.T) {
	rect := control.MonitorRect{Width: 100, Height: 100}
	q := newPositionQueue(&PositionPolicy{Rect: rect, Enabled: true})
	wrap := func(seq uint64, kind control.InputActionKind, code uint32, dx int32) queuedSessionFrame {
		raw, e := transport.EncodeInputPayload(control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: seq}, control.InputAction{Kind: kind, Code: code, DeltaX: dx})
		if e != nil {
			t.Fatal(e)
		}
		return queuedSessionFrame{frame: transport.Frame{Kind: transport.MessageInput, Payload: raw}}
	}
	packet := func(seq uint64) queuedSessionFrame {
		f := wrap(seq, control.InputPointerMove, 0, -4)
		f.frame.Kind = transport.MessageMotionRange
		f.frame.Payload = binary.BigEndian.AppendUint64(f.frame.Payload, uint64(200)<<32)
		return f
	}
	for _, f := range []queuedSessionFrame{packet(2), packet(4), wrap(5, control.InputPointerMove, 0, 1), wrap(6, control.InputButtonDown, 1, 0), packet(8)} {
		var item queuedInputFrame
		q.prepare(f, &item)
		if !q.push(&item) {
			t.Fatal("queue full")
		}
	}
	ahead := inputReadAhead{}
	for i, want := range []int32{95, 96} {
		item, ok := q.pop()
		if !ok {
			t.Fatal("lost path")
		}
		f := ahead.prepareQueuedFrame(item)
		x, _, valid := ahead.path.Target(rect, 0, 0)
		if f.err != nil || f.frame.Kind != transport.MessageInput || !valid || x != want || ahead.path.Count() != i+2 || ahead.path.Envelope(0).Sequence != uint64(i*2+1) {
			t.Fatal(i, x, f.err)
		}
	}
	item, ok := q.pop()
	if !ok || item.err != nil || item.first.Sequence != 6 || item.path.Count() != 0 {
		t.Fatal("button not preserved")
	}
	item, ok = q.pop()
	if !ok || item.err == nil {
		t.Fatal("accepted drag range")
	}
	var invalid queuedInputFrame
	newInputFrameQueue().prepare(packet(2), &invalid)
	if invalid.err == nil {
		t.Fatal("no range agreement")
	}
}
