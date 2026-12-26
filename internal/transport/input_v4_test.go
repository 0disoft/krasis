package transport

import (
	"bytes"
	"testing"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func TestInputV4Replay(t *testing.T) {
	id := func(s string) string { return v1.SeedID("test", s) }
	b := v1.Binding{Workspace: id("w"), Source: id("s"), Target: id("t"), Revision: 2, Term: 3, Lease: id("l"), Route: id("r"), Grant: 1}
	var oldTx, oldRx strictCounters
	tx, rx := inputV4Stream{binding: b}, inputV4Stream{binding: b}
	actions := []control.InputAction{{Kind: control.InputPointerMove, DeltaX: 3}, {Kind: control.InputButtonDown, Code: 1}, {Kind: control.InputPointerMove, DeltaX: -3}, {Kind: control.InputButtonUp, Code: 1}, {Kind: control.InputWheel, DeltaY: 1}, {Kind: control.InputKeyDown, Code: 30}, {Kind: control.InputKeyUp, Code: 30}, {Kind: control.InputPointerMove, DeltaY: -1}}
	for i, a := range actions {
		env := control.InputEnvelope{SessionID: "session", Epoch: "first", Sequence: uint64(i + 1)}
		raw, e := EncodeInputPayload(env, a)
		if e != nil {
			t.Fatal(e)
		}
		legacy, action, e := DecodeInputPayload(raw)
		if e != nil || legacy != env || action != a {
			t.Fatal("regular", i, e)
		}
		v3, e := oldTx.encode(raw)
		if e != nil {
			t.Fatal(e)
		}
		got, e := oldRx.decode(v3)
		if e != nil || !bytes.Equal(got, raw) {
			t.Fatal("v3", i, e)
		}
		data, e := tx.encode(raw)
		if e != nil {
			t.Fatal(e)
		}
		before := rx
		for j := 0; j < inputV4Header; j++ {
			data[j] ^= 1
			if _, err := rx.decode(data); err == nil || rx != before {
				t.Fatal("accepted mutated header", i, j)
			}
			data[j] ^= 1
		}
		if _, e = rx.decode(v3); e == nil {
			t.Fatal("downgrade")
		}
		got, e = rx.decode(data)
		if e != nil || !bytes.Equal(got, raw) || rx != tx {
			t.Fatal("v4", i, e)
		}
		if _, e = rx.decode(data); e == nil {
			t.Fatal("duplicate")
		}
	}
	if rx.event != 6 || rx.position != 2 {
		t.Fatal("drag must be reliable")
	}
	gap, _ := EncodeInputPayload(control.InputEnvelope{SessionID: "session", Epoch: "first", Sequence: 10}, actions[0])
	if _, e := tx.encode(gap); e == nil {
		t.Fatal("skipped position")
	}
	raw, _ := EncodeInputPayload(control.InputEnvelope{SessionID: "session", Epoch: "new", Sequence: 1}, actions[0])
	data, e := tx.encode(raw)
	if e != nil {
		t.Fatal(e)
	}
	stale := rx
	stale.binding.Term++
	if _, e = stale.decode(data); e == nil {
		t.Fatal("previous term")
	}
	if _, e = rx.decode(data); e != nil || rx.entry != 2 {
		t.Fatal("reentry", e)
	}
}
func TestInputV4Results(t *testing.T) {
	for _, kind := range []InputV4Outcome{InputApplied, InputReplaced, InputRejected, InputUnknown, InputCancel, InputReleased} {
		r := InputV4Result{Binding: [16]byte{1}, Entry: 1, Path: 1, Event: 2, First: 1, Last: 3, Outcome: kind}
		f, e := r.Frame()
		if e != nil || r.Check(f) != nil {
			t.Fatal(kind, e)
		}
		r.Path++
		if r.Check(f) == nil {
			t.Fatal("stale path")
		}
		r.First = 5
		if _, e = r.Frame(); e == nil {
			t.Fatal("inverted range")
		}
	}
}
