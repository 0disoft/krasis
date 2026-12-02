package x11desktop

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

func TestX11NativeRoundTrip(t *testing.T) {
	if os.Getenv("KRASIS_X11_TEST") != "1" {
		t.Skip("requires isolated Xvfb DISPLAY; injects input")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	d, err := Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err = d.SetPosition(ctx, 100, 100); err != nil {
		t.Fatal(err)
	}
	x, y, err := d.Move(ctx, 17, -9)
	if err != nil || x != 117 || y != 91 {
		t.Fatalf("relative move %d,%d: %v", x, y, err)
	}
	if err = d.Key(ctx, 0x1e, true); err != nil {
		t.Fatal(err)
	}
	held, err := d.AnyPressed(ctx)
	if err != nil || !held {
		t.Fatalf("key not held: %v", err)
	}
	if err = d.Key(ctx, 0x1e, false); err != nil {
		t.Fatal(err)
	}
	held, err = d.AnyPressed(ctx)
	if err != nil || held {
		t.Fatalf("key not released: %v", err)
	}
	for _, code := range []uint32{1, 2, 3, 4, 5} {
		if err = d.Button(ctx, code, true); err != nil {
			t.Fatal(err)
		}
		held, err = d.AnyPressed(ctx)
		if err != nil || !held {
			t.Fatalf("button %d admission missed held state: %v", code, err)
		}
		if err = d.Button(ctx, code, false); err != nil {
			t.Fatal(err)
		}
	}
	if err = d.Wheel(ctx, 60, 60); err != nil {
		t.Fatal(err)
	}
	if err = d.Wheel(ctx, 60, 60); err != nil {
		t.Fatal(err)
	}
	if err = d.Grab(ctx); err != nil {
		t.Fatal(err)
	}
	if err = d.Ungrab(ctx); err != nil {
		t.Fatal(err)
	}
	probe, err := Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	if err = probe.Grab(ctx); err != nil {
		t.Fatalf("capture leaked: %v", err)
	}
	if err = probe.Ungrab(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestX11MenuKeyRoundTrip(t *testing.T) {
	if os.Getenv("KRASIS_X11_TEST") != "1" {
		t.Skip("requires isolated Xvfb with the standard PC keymap")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d, err := Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err = d.Grab(ctx); err != nil {
		t.Fatal(err)
	}
	const menu = 0x1005d
	if err = d.Key(ctx, menu, true); err != nil {
		t.Fatal(err)
	}
	defer d.Key(context.Background(), menu, false)
	// The checked XTEST request has completed, so the grabbed press is queued.
	for {
		event, err := d.Poll()
		if err != nil || event == nil {
			t.Fatalf("no captured menu press: %v", err)
		}
		if press, ok := event.(xproto.KeyPressEvent); ok {
			if code, known := d.Scan(byte(press.Detail)); !known || code != menu {
				t.Fatalf("menu press decoded as %x, known=%t", code, known)
			}
			break
		}
	}
}

func BenchmarkX11PositionedMove(b *testing.B) {
	if os.Getenv("KRASIS_X11_TEST") != "1" {
		b.Skip("requires isolated Xvfb DISPLAY; injects input")
	}
	ctx := b.Context()
	d, err := Open(ctx)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	if err := d.SetPosition(ctx, 100, 100); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	dx := int32(1)
	for b.Loop() {
		x, y, err := d.Move(ctx, dx, 0)
		if err != nil || x != 100+(dx+1)/2 || y != 100 {
			b.Fatalf("relative move returned (%d,%d), %v", x, y, err)
		}
		dx = -dx
	}
}
