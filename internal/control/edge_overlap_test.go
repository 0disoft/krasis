package control

import (
	"math"
	"testing"
)

func TestOverlapMapsEndpointsBothWaysAcrossScreenSizes(t *testing.T) {
	a := EdgeOverlap{Local: EdgeSpan{20, 80}, Remote: EdgeSpan{5, 95}}
	for _, o := range []EdgeOverlap{a, a.Reversed()} {
		for _, size := range []int32{800, 1080, 1200, 1440, 2160, 32767} {
			lo, hi, ok := o.Remote.PixelBounds(size)
			if !ok || lo >= hi {
				t.Fatalf("bad interval %v (%d)", o.Remote, size)
			}
			for _, p := range []int32{lo - 1, lo, (lo + hi) / 2, hi, hi + 1} {
				captured, ok := o.Remote.Capture(NormalizeEdgeHeight(p, 0, size), size)
				if ok != (p >= lo && p <= hi) {
					t.Fatalf("boundary %d outside %d..%d returned %d, %t", p, lo, hi, captured, ok)
				}
				if !ok {
					continue
				}
				mapped, ok := o.FromRemote(captured)
				if !ok || !o.Local.Contains(mapped) {
					t.Fatal("mapped outside local segment", mapped, ok)
				}
				back, ok := o.Reversed().FromRemote(mapped)
				point, err := back.Coordinate(0, size)
				if !ok || err != nil || point < p-1 || point > p+1 {
					t.Fatalf("roundtrip %d mapped back to %d: %v", p, point, err)
				}
			}
		}
	}
}

func TestOverlapGateRequiresUsableLocalPhysicalGeometry(t *testing.T) {
	for _, edge := range []ScreenEdge{ScreenEdgeRight, ScreenEdgeLeft, ScreenEdgeTop, ScreenEdgeBottom} {
		cfg := BoundaryConfig{Edge: edge, ScreenLeft: -500, ScreenWidth: 1200, ScreenHeight: 800, RearmDistance: 32, EdgeSpan: EdgeSpan{20, 60}}
		d, err := NewBoundaryDetector(cfg)
		if err != nil {
			t.Fatal(err)
		}
		x, dx := d.end, int32(1)
		if edge.Low() {
			x, dx = d.origin, -1
		}
		dx, dy := edge.Point(dx, 0)
		action := InputAction{Kind: InputPointerMove, DeltaX: dx, DeltaY: dy}
		_, size := edge.Axis(cfg.ScreenWidth, cfg.ScreenHeight)
		for _, outside := range []EdgeHeight{0, NormalizeEdgeHeight(0, 0, size), NormalizeEdgeHeight(size-1, 0, size)} {
			if _, fired, err := d.observe(action, x, outside); err != nil || fired || !d.Armed() {
				t.Fatal("off-band moved or disarmed", outside, err)
			}
		}
		_, _, _ = d.observe(InputAction{Kind: InputButtonDown, Code: 1}, x, 0)
		if _, fired, err := d.observe(action, x, percentHeight(40)); fired || err != nil {
			t.Fatal("held drag was transferred", err)
		}
		_, _, _ = d.observe(InputAction{Kind: InputButtonUp, Code: 1}, x, 0)
		if v, fired, err := d.observe(action, x, percentHeight(40)); !fired || err != nil || !cfg.EdgeSpan.Contains(v.Height) {
			t.Fatal("crossing inside band failed", v, err)
		}
	}
	if (EdgeSpan{Start: math.MaxInt32, End: math.MinInt32}).Valid() {
		t.Fatal("overflow accepted")
	}
	for _, bad := range []string{"LEFT:00:40:15:80", "LEFT:10:12:15:80", "BOTTOM:10:90:20:99", "ABOVE:10:90:20:80", "LEFT:10:90:20:80\n"} {
		if _, _, err := ParseEdgeProfile(bad); err == nil {
			t.Fatal("accepted noncanonical or invalid profile", bad)
		}
	}
}
