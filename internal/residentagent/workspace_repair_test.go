//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"fmt"
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestMotionPathReplacement(t *testing.T) {
	for _, path := range []string{"repair", "repair-first", "repair-held", "repair-burst", "repair-control", "repair-rejected"} {
		t.Run(path, func(t *testing.T) { testPaths(t, "session-v4", path) })
	}
}

func (g *motionStall) replace(t *testing.T, ctx context.Context, path string, h *[2]previewHook, d [2]*previewDesktop) {
	h[0].cross(t, ctx, 0)
	intent := previewRead(t, ctx, d[1].armed)
	offer := func(a control.InputAction) {
		if !h[0].session.Offer(a) {
			t.Fatal("source stopped", a)
		}
	}
	expect := func(want string) {
		t.Helper()
		if got := previewRead(t, ctx, d[1].events); got != want {
			t.Fatal(got, want)
		}
	}
	if path != "repair-first" {
		offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 8})
		expect("move 8 0")
	}
	if path == "repair-held" {
		offer(control.InputAction{Kind: control.InputKeyDown, Code: 30})
		expect("+30")
	}
	g.freeze.Store(true)
	offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 11})
	previewRead(t, ctx, g.blocked)
	if path == "repair-burst" {
		for range 24 {
			offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 1})
		}
		for range 26 {
			if previewRead(t, ctx, d[0].sent) != control.InputPointerMove {
				t.Fatal("unexpected event")
			}
		}
	}
	if path == "repair-control" {
		offer(control.InputAction{Kind: control.InputKeyDown, Code: 30})
		offer(control.InputAction{Kind: control.InputKeyUp, Code: 30})
		// The primary marker precedes both events. Wait until the sender
		// has actually handed them to TLS before breaking the other socket.
		for previewRead(t, ctx, d[0].sent) != control.InputKeyUp {
		}
	}
	g.rejectNew.Store(path == "repair-rejected")
	close(g.cut)
	previewRead(t, ctx, g.done)
	if path == "repair-held" {
		expect("-30")
		for i, dev := range d {
			h[i] = previewRead(t, ctx, dev.hooks)
		}
		return
	}
	if path == "repair-control" || path == "repair-rejected" {
		for i, dev := range d {
			h[i] = previewRead(t, ctx, dev.hooks)
		}
		if len(d[1].events) != 0 {
			t.Fatal("uncertain event was applied")
		}
		return
	}
	if path == "repair-burst" {
		total := 0
		for total < 35 {
			got := previewRead(t, ctx, d[1].events)
			var x int
			if _, e := fmt.Sscanf(got, "move %d 0", &x); e != nil || x <= 0 {
				t.Fatal(got)
			}
			total += x
		}
		if total != 35 {
			t.Fatal("incorrect coverage", total)
		}
	} else {
		expect("move 11 0")
	}
	if !h[0].session.Active() || len(d[0].hooks) != 0 || len(d[1].hooks) != 0 {
		t.Fatal("input ownership changed")
	}
	offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 7})
	expect("move 7 0")
	offer(control.InputAction{Kind: control.InputButtonDown, Code: 1})
	expect("verified")
	expect("+1")
	offer(control.InputAction{Kind: control.InputButtonUp, Code: 1})
	expect("-1")
	d[1].returns <- intent
	h[0].wait(t, ctx, false)
}

func (d *previewDesktop) ObserveSourceAction(a control.InputAction)  { d.sent <- a.Kind }
func (*previewDesktop) ObserveBoundaryIntent(control.BoundaryIntent) {}
