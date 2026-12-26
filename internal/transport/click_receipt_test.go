package transport

import (
	"bytes"
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestClickReceiptRangeAndReplay(t *testing.T) {
	out, in := rangeStream(), rangeStream()
	span := packMotion([]motionPacket{motionSample(t, &out, 1, delta(100, 0)), motionSample(t, &out, 2, delta(-5, 0))})
	tx := entryConfirmation{every: true, sentRange: extentOf(span)}
	rx := entryConfirmation{every: true, v4: &in}
	var previous Frame
	for _, seq := range []int{3, 5} {
		down := motionSample(t, &out, seq, control.InputAction{Kind: control.InputButtonDown, Code: 1})
		err := tx.beforeClick(t.Context(), down.data, func(probe Frame) error {
			if seq == 3 {
				if _, err := rx.receive(&probe, strictCounters{}); err == nil || rx.pending != nil {
					t.Fatal("confirmed before movement")
				}
				if _, n, err := in.unpackMotion(span); err != nil || n != 2 {
					t.Fatal(n, err)
				}
				rx.receivedRange = extentOf(span)
			} else if _, err := tx.receive(&previous, strictCounters{}); err == nil {
				t.Fatal("previous ack reused")
			}
			if _, err := rx.receive(&probe, strictCounters{}); err != nil || !IsClickProbe(probe) {
				t.Fatal(err)
			}
			env, reply, err := EntryProbe(probe)
			if err != nil || env.Sequence != uint64(seq) {
				t.Fatal(env, err)
			}
			proof := reply.Payload[len(reply.Payload)-resultV4Size:]
			want := InputV4Result{Binding: in.reference, Entry: 1, Path: 1, Event: out.event, First: 1, Last: 2, Outcome: InputReplaced}
			if err := want.Check(Frame{Kind: MessageControl, Payload: proof}); err != nil {
				t.Fatal(err)
			}
			for i := range reply.Payload {
				bad := Frame{Kind: MessageControl, Payload: bytes.Clone(reply.Payload)}
				bad.Payload[i] ^= 1
				if ok, _ := tx.receive(&bad, strictCounters{}); ok {
					t.Fatal("altered confirmation", i)
				}
			}
			if ok, e := tx.receive(&reply, strictCounters{}); !ok || e != nil {
				t.Fatal(e)
			}
			if _, e := tx.receive(&reply, strictCounters{}); e == nil {
				t.Fatal("duplicate ack")
			}
			previous = reply
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		press := Frame{Kind: MessageInput, Payload: down.data}
		if _, err := rx.receive(&press, strictCounters{}); err != nil {
			t.Fatal(err)
		}
		if _, err := in.decode(down.data); err != nil {
			t.Fatal(err)
		}
		if _, err := rx.receive(&press, strictCounters{}); err == nil {
			t.Fatal("duplicate press")
		}
		up := motionSample(t, &out, seq+1, control.InputAction{Kind: control.InputButtonUp, Code: 1})
		if _, err := in.decode(up.data); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClickReceiptClose(t *testing.T) {
	out, in := rangeStream(), rangeStream()
	tx := entryConfirmation{every: true, closed: make(chan struct{})}
	rx := entryConfirmation{every: true, v4: &in}
	down := motionSample(t, &out, 1, control.InputAction{Kind: control.InputButtonDown, Code: 1})
	var late Frame
	err := tx.beforeClick(t.Context(), down.data, func(probe Frame) error {
		if _, err := rx.receive(&probe, strictCounters{}); err != nil {
			t.Fatal(err)
		}
		_, reply, err := EntryProbe(probe)
		if err != nil {
			t.Fatal(err)
		}
		late = reply
		close(tx.closed)
		return nil
	})
	if err == nil {
		t.Fatal("authorized after close")
	}
	if _, err := tx.receive(&late, strictCounters{}); err == nil {
		t.Fatal("accepted late receipt")
	}
}
