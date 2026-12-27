package control

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestEdgeGesture(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, mode := range []string{"double", "hold"} {
			d, err := NewBoundaryDetector(BoundaryConfig{Gesture: mode, Edge: ScreenEdgeRight, ScreenWidth: 100, RearmDistance: 12})
			if err != nil {
				t.Fatal(err)
			}
			push := func(x, dx int32) bool {
				_, ok, err := d.Observe(InputAction{Kind: InputPointerMove, DeltaX: dx}, x)
				if err != nil {
					t.Fatal(err)
				}
				return ok
			}
			for range 10000 {
				push(70, -1)
				if push(99, 1) || push(99, 1) {
					t.Fatal("early", mode)
				}
				if mode == "double" {
					push(70, -1)
				}
				time.Sleep(200 * time.Millisecond)
				if !push(99, 1) || push(99, 1) {
					t.Fatal("missing or repeated", mode)
				}
			}
		}
	})
}

func TestEdgeGestureTransitions(t *testing.T) {
	type sample struct {
		afterMS  int
		x        int32
		switchPC bool
	}
	for _, tc := range []struct {
		name, mode string
		samples    []sample
	}{
		{"double requires full retreat", "double", []sample{
			{0, 99, false}, {10, 88, false}, {10, 99, false},
			{10, 87, false}, {620, 99, true},
		}},
		{"expired push starts a new pair", "double", []sample{
			{0, 99, false}, {1, 87, false}, {650, 99, false},
			{1, 87, false}, {199, 99, true},
		}},
		{"hold minimum", "hold", []sample{
			{0, 99, false}, {179, 99, false}, {1, 99, true},
		}},
		{"hold maximum", "hold", []sample{
			{0, 99, false}, {500, 99, true},
		}},
		{"expired hold starts over", "hold", []sample{
			{0, 99, false}, {501, 99, false}, {180, 99, true},
		}},
		{"moving away cancels hold", "hold", []sample{
			{0, 99, false}, {179, 98, false}, {1, 99, false}, {180, 99, true},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, err := NewBoundaryDetector(BoundaryConfig{
					Gesture: tc.mode, Edge: ScreenEdgeRight, ScreenWidth: 100, RearmDistance: 12,
				})
				if err != nil {
					t.Fatal(err)
				}
				emitter, err := NewBoundaryIntentEmitter(d)
				if err != nil {
					t.Fatal(err)
				}
				for i, step := range tc.samples {
					time.Sleep(time.Duration(step.afterMS) * time.Millisecond)
					dx := int32(1)
					if step.x < 99 {
						dx = -1
					}
					action := InputAction{Kind: InputPointerMove, DeltaX: dx}
					if err := emitter.ObserveHeight(action, step.x, 32768); err != nil {
						t.Fatal(err)
					}
					select {
					case intent := <-emitter.Intents():
						if !step.switchPC || intent.Edge != ScreenEdgeRight || intent.Height != 32768 {
							t.Fatalf("sample %d: unexpected switch %+v", i, intent)
						}
					default:
						if step.switchPC {
							t.Fatalf("sample %d: missing switch", i)
						}
					}
				}
			})
		})
	}
}
