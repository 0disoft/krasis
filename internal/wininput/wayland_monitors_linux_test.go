//go:build dual_monitor_preview

package wininput

import (
	"context"
	"errors"
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestWaylandPreviewSelectsAnExteriorBeforeRegisteringCapture(t *testing.T) {
	for _, edge := range []control.ScreenEdge{control.ScreenEdgeLeft, control.ScreenEdgeTop} {
		t.Run(string(edge), func(t *testing.T) {
			input := &pointerCommands{}
			p := &WaylandPointer{input: input, edge: edge, rearm: 32, events: make(chan pointerMessage, 5), done: make(chan struct{})}
			for _, message := range []pointerMessage{{"zone_origin", 0, -40}, {"zone_extent", 1920, 1080},
				{"zone_origin", -1536, -40}, {"zone_extent", 1536, 864}, {"ready", 1536, 864}} {
				p.events <- message
			}
			err := p.waitForWaylandReady(t.Context(), nil, nil)
			if edge == control.ScreenEdgeTop {
				if !errors.Is(err, ErrUnsupportedInput) || input.Len() != 0 {
					t.Fatal("ambiguous edge registered with portal", err, input.String())
				}
				return
			}
			if err != nil || input.String() != "select 1\n" || p.size.Left != -1536 || p.size.Top != -40 || !p.size.Valid() {
				t.Fatal(err, input.String(), p.size)
			}
			config := control.BoundaryConfig{Edge: edge, ScreenLeft: p.size.Left, ScreenTop: p.size.Top, ScreenWidth: p.size.Width, ScreenHeight: p.size.Height, RearmDistance: 32}
			detector, err := control.NewBoundaryDetector(config)
			if err != nil {
				t.Fatal(err)
			}
			emitter, err := control.NewBoundaryIntentEmitter(detector)
			if err != nil {
				t.Fatal(err)
			}
			for _, y := range []int64{430, 220} {
				if err := p.observe(nil, emitter, pointerMessage{"edge", 10, y}); err != nil {
					t.Fatal(err)
				}
				select {
				case intent := <-emitter.Intents():
					if intent.X != -1536 || intent.Height != control.NormalizeEdgeHeight(int32(y), 0, 864) {
						t.Fatal(intent)
					}
				default:
					t.Fatal("selected screen did not generate a crossing")
				}
				p.DeactivateProfile(control.WithEdgeHeight(context.Background(), 65536))
			}
			if input.String() != "select 1\nrelease 10 863\nrelease 10 863\n" {
				t.Fatal(input.String())
			}
		})
	}
}

func TestWaylandPreviewDistinguishesCleanZoneRetirementFromProcessFailure(t *testing.T) {
	p := &WaylandPointer{input: &pointerCommands{}, done: make(chan struct{})}
	p.geometryChanged.Store(true)
	if p.DisplayChanged() {
		t.Fatal("running helper was reported as retired")
	}
	close(p.done)
	if !p.DisplayChanged() || p.pauseCapture() != nil {
		t.Fatal("clean zone retirement requires no pause acknowledgement from closed helper")
	}
	p.err = errors.New("helper failed")
	if p.DisplayChanged() || p.pauseCapture() == nil {
		t.Fatal("helper failure was treated as a successful retirement")
	}
}

func TestWaylandMonitorChoosesSharedTopByPosition(t *testing.T) {
	input := &pointerCommands{}
	p := &WaylandPointer{slot: control.ScreenEdgeLeft, input: input, edge: control.ScreenEdgeTop, rearm: 32, events: make(chan pointerMessage, 5), done: make(chan struct{})}
	for _, m := range []pointerMessage{{"zone_origin", 0, -40}, {"zone_extent", 1920, 1080}, {"zone_origin", -1536, -40}, {"zone_extent", 1536, 864}, {"ready", 1536, 864}} {
		p.events <- m
	}
	if err := p.waitForWaylandReady(t.Context(), nil, nil); err != nil || input.String() != "select 1\n" || p.size.Left != -1536 {
		t.Fatal(err, input.String(), p.size)
	}
}

func TestWaylandMixedScaleStackRejectsStaleReady(t *testing.T) {
	// Logical extents from a 125% laptop below a 150% external display.
	for _, test := range []struct {
		edge          control.ScreenEdge
		index         string
		width, height int64
		stale         bool
	}{
		{"TOP", "1", 1707, 960, false}, {"BOTTOM", "0", 1536, 864, false}, {"TOP", "1", 1536, 864, true},
	} {
		input := &pointerCommands{}
		p := &WaylandPointer{input: input, edge: test.edge, rearm: 32, events: make(chan pointerMessage, 5), done: make(chan struct{})}
		for _, msg := range []pointerMessage{{"zone_origin", 0, 0}, {"zone_extent", 1536, 864}, {"zone_origin", -80, -960}, {"zone_extent", 1707, 960}, {"ready", test.width, test.height}} {
			p.events <- msg
		}
		err := p.waitForWaylandReady(t.Context(), nil, nil)
		if input.String() != "select "+test.index+"\n" {
			t.Fatal(test, input.String())
		}
		if test.stale {
			if !errors.Is(err, ErrDisplayGeometryChanged) {
				t.Fatal("stale geometry accepted", err)
			}
		} else if err != nil || !p.size.Valid() {
			t.Fatal(test, err, p.size)
		}
	}
}
