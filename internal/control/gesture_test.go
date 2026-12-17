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
