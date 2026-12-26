//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

type pauseDisplay struct {
	started       atomic.Bool
	busy, release chan struct{}
}

func (d *previewDesktop) ReadMotionAnchor(context.Context) (int32, int32, error) {
	d.events <- "anchor"
	return 120, 80, nil
}
func TestMotionPause(t *testing.T) {
	for _, path := range []string{"pause", "pause-full", "pause-key", "pause-timeout", "pause-unilateral"} {
		t.Run(path, func(t *testing.T) { testPaths(t, "session-v4", path) })
	}
}
func exercisePause(t *testing.T, ctx context.Context, path string, p *previewPair, h *[2]previewHook, d [2]*previewDesktop) {
	h[0].cross(t, ctx, 0)
	intent := previewRead(t, ctx, d[1].armed)
	intent.Height = control.NormalizeEdgeHeight(37, 0, 101)
	send := func(a control.InputAction) {
		if !h[0].session.Offer(a) {
			t.Fatal("rejected", a)
		}
	}
	move := func(dx int32) { send(control.InputAction{Kind: control.InputPointerMove, DeltaX: dx}) }
	expect := func(want string) {
		if got := previewRead(t, ctx, d[1].events); got != want {
			t.Fatalf("want %s, got %s", want, got)
		}
	}
	stats := p.nodes[0].operations.positions.Load()
	wait := func(paused bool) {
		deadline := time.Now().Add(time.Second)
		for stats.paused.Load() != paused {
			if time.Now().After(deadline) {
				t.Fatal("pause state", paused, "peer", p.nodes[1].operations.positions.Load().paused.Load(), "reconnect", len(d[0].hooks))
			}
			time.Sleep(time.Millisecond)
		}
	}
	move(1)
	previewRead(t, ctx, d[1].stall.busy)
	previewRead(t, ctx, d[0].sent)
	move(17)
	previewRead(t, ctx, d[0].sent)
	if path == "pause-full" {
		for range 2048 {
			move(2)
		}
	}
	if path == "pause-unilateral" {
		time.Sleep(85 * time.Millisecond)
		if stats.paused.Load() {
			t.Fatal("one-sided pause")
		}
		close(d[1].stall.release)
		expect("move 1 0")
		expect("move 17 0")
	} else {
		wait(true)
		if path == "pause-key" || path == "pause-timeout" {
			if path == "pause-key" && h[0].session.Offer(control.InputAction{Kind: control.InputKeyDown, Code: 30}) {
				t.Fatal("key accepted")
			}
			if path == "pause-key" {
				close(d[1].stall.release)
			}
			for i, dev := range d {
				h[i] = previewRead(t, ctx, dev.hooks)
			}
			for len(d[1].events) > 0 {
				if e := <-d[1].events; e != "move 1 0" && e != "anchor" {
					t.Fatal("replayed", e)
				}
			}
			return
		}
		for range 4096 {
			move(10)
		}
		send(control.InputAction{Kind: control.InputButtonDown, Code: 1})
		if stats.droppedUntil.Load() == 0 {
			t.Fatal("no click notice")
		}
		close(d[1].stall.release)
		expect("move 1 0")
		expect("anchor")
		wait(false)
		send(control.InputAction{Kind: control.InputButtonUp, Code: 1})
		move(3)
		expect("move 3 0")
		send(control.InputAction{Kind: control.InputButtonDown, Code: 1})
		expect("verified")
		expect("+1")
		send(control.InputAction{Kind: control.InputButtonUp, Code: 1})
		expect("-1")
	}
	d[1].returns <- intent
	h[0].wait(t, ctx, false)
}

func TestMotionPauseEligibility(t *testing.T) {
	o := new(Operations)
	policy := o.positionPolicy("g", 1, control.MonitorRect{Width: 100, Height: 100}, true)
	policy.Replaced()
	for range 99 {
		policy.ObserveWait(time.Millisecond)
	}
	if o.pauseEligible("g", 1) {
		t.Fatal("partial window")
	}
	policy.ObserveWait(time.Millisecond)
	if !o.pauseEligible("g", 1) || o.pauseEligible("other", 1) || o.pauseEligible("g", 2) {
		t.Fatal("group scope")
	}
	for range 100 {
		policy.ObserveWait(50 * time.Millisecond)
	}
	if o.pauseEligible("g", 1) {
		t.Fatal("slow group")
	}
	o.positions.Load().fallback.Store(true)
	o.positions.Load().current.Store(int64(time.Millisecond))
	policy = o.positionPolicy("g", 1, control.MonitorRect{Width: 100, Height: 100}, true)
	if o.pauseEligible("g", 1) {
		t.Fatal("reused pre-fallback sample")
	}
	for range 100 {
		policy.ObserveWait(time.Millisecond)
	}
	if o.pauseEligible("g", 1) {
		t.Fatal("reused pre-fallback replacement")
	}
	policy.Replaced()
	if !o.pauseEligible("g", 1) {
		t.Fatal("new sample rejected")
	}
}
