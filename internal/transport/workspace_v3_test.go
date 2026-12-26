package transport

import (
	"encoding/json"
	"testing"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func TestPositionOrdering(t *testing.T) {
	id := func(s string) string { return v1.SeedID("test", s) }
	b := v1.Binding{Workspace: id("w"), Source: id("a"), Target: id("b"), Session: id("s"), Epoch: id("e"), Lease: id("l"), Route: id("r"), Grant: 1, Term: 2, Revision: 1}
	newStream := func() *CursorStream { return NewCursorStream(b, id("screen"), false) }
	tx, rx := newStream(), newStream()
	target := &Target{500, 600}
	move, _, e := tx.Encode(Sample{control.InputAction{Kind: control.InputPointerMove}, target})
	if e != nil {
		t.Fatal(e)
	}
	key, _, e := tx.Encode(Sample{Action: control.InputAction{Kind: control.InputKeyDown, Code: 30}})
	if e != nil {
		t.Fatal(e)
	}
	click, p, e := tx.Encode(Sample{control.InputAction{Kind: control.InputButtonDown, Code: 1}, target})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = rx.Decode(click); e == nil {
		t.Fatal("missing movement")
	}
	if _, e = rx.Decode(move); e != nil {
		t.Fatal(e)
	}
	if _, e = rx.Decode(click); e == nil {
		t.Fatal("key gap")
	}
	if _, e = rx.Decode(key); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*InputV3){
		func(x *InputV3) { x.Epoch = id("old") }, func(x *InputV3) { x.Display = id("other") }, func(x *InputV3) { x.Revision++ }, func(x *InputV3) { x.Target = &Target{} }, func(x *InputV3) { x.Position++ }, func(x *InputV3) { x.Event-- },
	} {
		x := p
		mutate(&x)
		data, e := json.Marshal(x)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = rx.Decode(Frame{Kind: MessageInput, Payload: data}); e == nil {
			t.Fatal("accepted wrong anchor")
		}
	}
	if _, e = rx.Decode(click); e != nil {
		t.Fatal(e)
	}
	if _, e = rx.Decode(click); e == nil {
		t.Fatal("duplicate")
	}
	if p.CheckReceipt(p.Receipt(true, false)) == nil || p.CheckReceipt(p.Receipt(false, true)) == nil || p.CheckReceipt(p.Receipt(true, true)) != nil {
		t.Fatal("receipt")
	}
}
func TestStrictCounters(t *testing.T) {
	var a, b strictCounters
	data, e := EncodeInputPayload(control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: 1}, control.InputAction{Kind: control.InputPointerMove, DeltaX: 10})
	if e != nil {
		t.Fatal(e)
	}
	first, e := a.encode(data)
	if e != nil {
		t.Fatal(e)
	}
	second, e := a.encode(data)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = b.decode(second); e == nil {
		t.Fatal("movement gap")
	}
	if _, e = b.decode(data); e == nil {
		t.Fatal("legacy")
	}
	if _, e = b.decode(first); e != nil {
		t.Fatal(e)
	}
	if _, e = b.decode(first); e == nil {
		t.Fatal("duplicate")
	}
}
