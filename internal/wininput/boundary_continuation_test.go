package wininput

import (
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

func TestBoundaryContinuationRequiresNewOutwardMotion(t *testing.T) {
	for _, edge := range []control.ScreenEdge{control.ScreenEdgeLeft, control.ScreenEdgeRight, control.ScreenEdgeTop, control.ScreenEdgeBottom} {
		t.Run(string(edge), func(t *testing.T) {
			start := time.Now()
			config := control.BoundaryConfig{Edge: edge, ScreenLeft: -200, ScreenTop: -100, ScreenWidth: 600, ScreenHeight: 500, RearmDistance: 16}
			normal, extent := config.AxisBounds()
			delta := int32(-1)
			if !edge.Low() {
				normal += extent - 1
				delta = 1
			}
			dx, dy := edge.Point(delta, 0)
			action := control.InputAction{Kind: control.InputPointerMove, DeltaX: dx, DeltaY: dy}
			for _, tt := range []struct {
				name      string
				interrupt func(*BoundaryContinuation)
				sample    control.InputAction
				at        time.Duration
				want      bool
			}{
				{name: "continuous", sample: action, at: 100 * time.Millisecond, want: true},
				{name: "inward", sample: control.InputAction{Kind: control.InputPointerMove, DeltaX: -dx, DeltaY: -dy}, at: 100 * time.Millisecond},
				{name: "no movement", sample: control.InputAction{Kind: control.InputKeyDown}, at: 100 * time.Millisecond},
				{name: "paused", sample: action, at: 201 * time.Millisecond},
				{name: "click", interrupt: func(g *BoundaryContinuation) { g.invalidate() }, sample: action, at: 100 * time.Millisecond},
				{name: "left edge and returned", interrupt: func(g *BoundaryContinuation) {
					g.observe(start.Add(90*time.Millisecond), false)
					g.observe(start.Add(95*time.Millisecond), true)
				}, sample: action, at: 100 * time.Millisecond},
				{name: "foreground changed", interrupt: func(g *BoundaryContinuation) { g.foreground = func() bool { return false } }, sample: action, at: 100 * time.Millisecond},
				{name: "lifetime elapsed", interrupt: func(g *BoundaryContinuation) {
					for at := 100 * time.Millisecond; at < boundaryContinuityLifetime; at += 100 * time.Millisecond {
						g.observe(start.Add(at), true)
					}
				}, sample: action, at: boundaryContinuityLifetime},
			} {
				t.Run(tt.name, func(t *testing.T) {
					g := &BoundaryContinuation{config: config, start: start, first: make(chan struct{}), foreground: func() bool { return true }}
					g.observe(start.Add(75*time.Millisecond), true)
					if tt.interrupt != nil {
						tt.interrupt(g)
					}
					if got := g.Confirm(config, start.Add(tt.at), tt.sample, normal, 5000); got != tt.want {
						t.Fatalf("confirmed = %v, want %v", got, tt.want)
					}
					if g.Confirm(config, start.Add(tt.at), action, normal, 5000) {
						t.Fatal("replayed a consumed gesture")
					}
				})
			}
		})
	}
}

func TestBoundaryContinuationCannotMoveAcrossChangedLayout(t *testing.T) {
	start := time.Now()
	config := control.BoundaryConfig{Edge: control.ScreenEdgeRight, ScreenWidth: 100, ScreenHeight: 100, RearmDistance: 16}
	g := &BoundaryContinuation{config: config, start: start, first: make(chan struct{}), foreground: func() bool { return true }}
	g.observe(start, true)
	config.ScreenWidth++
	action := control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}
	if g.Confirm(config, start, action, 100, 5000) {
		t.Fatal("used a gesture on a changed display")
	}
}
