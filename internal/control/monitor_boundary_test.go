package control

import (
	"math"
	"testing"
)

func TestDualMonitorEdgeSelectsOnlyUniqueExterior(t *testing.T) {
	left := MonitorRect{Left: -1536, Top: -80, Width: 1536, Height: 864}
	right := MonitorRect{Width: 1920, Height: 1080}
	aligned := MonitorRect{Left: -1280, Width: 1280, Height: 1080}
	bottom := MonitorRect{Top: 1080, Width: 1280, Height: 720}
	corner := MonitorRect{Left: -1280, Top: -720, Width: 1280, Height: 720}
	overlap := MonitorRect{Left: -700, Width: 1280, Height: 720}
	overflow := MonitorRect{Left: math.MaxInt32 - 63, Width: 64, Height: 720}
	for _, test := range []struct {
		name     string
		monitors [2]MonitorRect
		edge     ScreenEdge
		index    int
	}{
		{"left of negative origin", [2]MonitorRect{right, left}, ScreenEdgeLeft, 1},
		{"right of mixed resolutions", [2]MonitorRect{right, left}, ScreenEdgeRight, 0},
		{"short monitor top above neighbor", [2]MonitorRect{left, right}, ScreenEdgeTop, 0},
		{"shared top is ambiguous", [2]MonitorRect{aligned, right}, ScreenEdgeTop, -1},
		{"shared bottom is ambiguous", [2]MonitorRect{aligned, right}, ScreenEdgeBottom, -1},
		{"vertical stack", [2]MonitorRect{bottom, right}, ScreenEdgeBottom, 0},
		{"vertical stack shared left", [2]MonitorRect{bottom, right}, ScreenEdgeLeft, -1},
		{"corner only", [2]MonitorRect{corner, right}, ScreenEdgeRight, -1},
		{"overlapping displays", [2]MonitorRect{overlap, right}, ScreenEdgeRight, -1},
		{"mirrored displays", [2]MonitorRect{right, right}, ScreenEdgeRight, -1},
		{"overflow", [2]MonitorRect{right, overflow}, ScreenEdgeLeft, -1},
	} {
		t.Run(test.name, func(t *testing.T) {
			index, ok := DualMonitorEdge(test.monitors, test.edge)
			if ok != (test.index >= 0) || ok && index != test.index {
				t.Fatal(index, ok)
			}
		})
	}
	if !left.Contains(-1536, -80) || left.Contains(0, 0) || left.Contains(-1537, 0) {
		t.Fatal("monitor containment included the adjoining display or gap")
	}
}
