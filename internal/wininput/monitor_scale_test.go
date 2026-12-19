//go:build linux || windows

package wininput

import (
	"errors"
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestSelectedPositionKeepsPhysicalDPIAcrossEnumerationAndDockChanges(t *testing.T) {
	// Windows reports physical bounds, with 120 and 144 effective DPI at
	// 125 and 150 percent. Wayland leaves the corresponding DPI unknown.
	for _, vertical := range []bool{false, true} {
		a := control.MonitorRect{Width: 1920, Height: 1080}
		b := control.MonitorRect{Width: 2560, Height: 1440}
		first, last := control.ScreenEdgeLeft, control.ScreenEdgeRight
		if vertical {
			a.Top = -a.Height
			first, last = control.ScreenEdgeTop, control.ScreenEdgeBottom
		} else {
			a.Left = -a.Width
		}
		for _, rev := range []bool{false, true} {
			pair := [2]control.MonitorRect{a, b}
			dpi := [2]uint32{120, 144}
			if rev {
				pair[0], pair[1] = pair[1], pair[0]
				dpi[0], dpi[1] = dpi[1], dpi[0]
			}
			for edge, want := range map[control.ScreenEdge]uint32{first: 120, last: 144} {
				i, ok := control.SelectMonitorEdge(pair, edge, "")
				if !ok {
					t.Fatal(edge)
				}
				original := dualDisplayGeometry(pair, i, dpi)
				if pos, n := original.SelectedPosition(); pos != string(edge) || n != want {
					t.Fatal(pos, n, edge, want)
				}
				if pos, n := dualDisplayGeometry(pair, i, [2]uint32{}).SelectedPosition(); pos != string(edge) || n != 0 {
					t.Fatal("invented DPI", pos, n)
				}
				scaled := original
				scaled.DPI[i] = 96
				for _, change := range []DisplayGeometry{scaled, {Count: 1, Width: b.Width, Height: b.Height}} {
					current := original
					native := &geometryCapture{onActivate: func() { current = change }}
					guard := guardedSourceActivation{SourceActivation: native, check: func() error {
						if original != current {
							return ErrDisplayGeometryChanged
						}
						return nil
					}}
					if err := guard.Activate(); !errors.Is(err, ErrDisplayGeometryChanged) || native.active {
						t.Fatal("stale capture retained", edge, err)
					}
				}
			}
		}
	}
}
