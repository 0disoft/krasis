package transport

import (
	"bytes"
	"context"
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestEntryConfirmationOrdering(t *testing.T) {
	var tx, rx entryConfirmation
	var a, b strictCounters
	encode := func(seq uint64, epoch string, action control.InputAction) []byte {
		t.Helper()
		data, e := EncodeInputPayload(control.InputEnvelope{SessionID: "session", Epoch: epoch, Sequence: seq}, action)
		if e != nil {
			t.Fatal(e)
		}
		f, e := a.encode(data)
		if e != nil {
			t.Fatal(e)
		}
		return f
	}
	send := func(data []byte) {
		t.Helper()
		frame := Frame{Kind: MessageInput, Payload: data}
		if skip, e := rx.receive(&frame, b); skip || e != nil {
			t.Fatal(e)
		}
		if _, e := b.decode(data); e != nil {
			t.Fatal(e)
		}
	}
	var probes int
	var ack Frame
	write := func(f Frame) error {
		probes++
		if skip, e := rx.receive(&f, b); skip || e != nil || f.Kind != MessageEntryProbe {
			t.Fatal("probe", e)
		}
		_, reply, e := EntryProbe(f)
		if e != nil {
			t.Fatal(e)
		}
		ack = reply
		if skip, e := tx.receive(&reply, a); !skip || e != nil {
			t.Fatal("verified", e)
		}
		return nil
	}
	for _, epoch := range []string{"one", "two"} {
		move := encode(1, epoch, control.InputAction{Kind: control.InputPointerMove, DeltaX: 1})
		if e := tx.beforeClick(t.Context(), move, write); e != nil {
			t.Fatal(e)
		}
		send(move)
		for i := range 2 {
			data := encode(uint64(2+i*2), epoch, control.InputAction{Kind: control.InputButtonDown, Code: 1})
			if i == 0 {
				f := Frame{Kind: MessageInput, Payload: data}
				if _, e := rx.receive(&f, b); e == nil {
					t.Fatal("missing probe")
				}
			}
			if e := tx.beforeClick(t.Context(), data, write); e != nil {
				t.Fatal(e)
			}
			send(data)
			if _, e := tx.receive(&ack, a); e == nil {
				t.Fatal("duplicate receipt")
			}
			send(encode(uint64(3+i*2), epoch, control.InputAction{Kind: control.InputButtonUp, Code: 1}))
		}
	}
	if probes != 2 {
		t.Fatal(probes)
	}
}
func TestEntryConfirmationRejectsWrongPosition(t *testing.T) {
	var tx, rx entryConfirmation
	var a, b strictCounters
	payload, e := EncodeInputPayload(control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: 1}, control.InputAction{Kind: control.InputButtonDown, Code: 1})
	if e != nil {
		t.Fatal(e)
	}
	data, e := a.encode(payload)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := tx.beforeClick(ctx, data, func(f Frame) error {
		bad := Frame{Kind: f.Kind, Payload: bytes.Clone(f.Payload)}
		bad.Payload[18]++
		if _, e := rx.receive(&bad, b); e == nil {
			t.Fatal("invalid position")
		}
		if _, e := rx.receive(&f, b); e != nil {
			t.Fatal(e)
		}
		_, reply, e := EntryProbe(f)
		if e != nil {
			t.Fatal(e)
		}
		reply.Payload[18]++
		if _, e := tx.receive(&reply, a); e == nil {
			t.Fatal("stale ack")
		}
		cancel()
		return nil
	})
	if err != context.Canceled || tx.sent != (entryEpoch{}) {
		t.Fatal("unverified click", err)
	}
}

func TestEntryConfirmationInterrupted(t *testing.T) {
	tx := entryConfirmation{closed: make(chan struct{})}
	payload, e := EncodeInputPayload(control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: 1}, control.InputAction{Kind: control.InputButtonDown, Code: 1})
	if e != nil {
		t.Fatal(e)
	}
	var c strictCounters
	data, e := c.encode(payload)
	if e != nil {
		t.Fatal(e)
	}
	attempts := 0
	e = tx.beforeClick(t.Context(), data, func(Frame) error { attempts++; close(tx.closed); return nil })
	if e == nil || attempts != 1 || tx.sent != (entryEpoch{}) {
		t.Fatal("unexpected replay", e)
	}
}
