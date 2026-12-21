package wininput

import (
	"testing"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func TestSplitDesktopBounds(t *testing.T) {
	g := DisplayGeometry{Count: 2, Left: -1080, Top: -840, Width: 3000, Height: 1920}
	screens := []v1.Screen{
		{Physical: v1.SeedID("monitor", "left"), Stamp: 1, Rect: control.MonitorRect{Left: -1080, Top: -840, Width: 1080, Height: 1920}, ScaleMilli: 1250, Rotation: 90},
		{Physical: v1.SeedID("monitor", "right"), Stamp: 2, Rect: control.MonitorRect{Width: 1920, Height: 1080}, ScaleMilli: 1500}}
	if !matchesDesktop(g, screens) || matchesDesktop(g, screens[:1]) {
		t.Fatal("desktop extent")
	}
	g.Top++
	if matchesDesktop(g, screens) {
		t.Fatal("changed origin")
	}
}
