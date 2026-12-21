//go:build (windows || linux) && desktop

package workspacehost

import (
	"runtime"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/wininput"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *WorkspaceService) MonitorSlot(edge string) string {
	if !wininput.DualMonitorPreview || !s.live() {
		return "disabled"
	}
	slot, err := appsettings.MonitorSlot(s.base, control.ScreenEdge(edge))
	if err != nil {
		return "unavailable"
	}
	return string(slot)
}
func (s *WorkspaceService) SetMonitorSlot(edge, slot string) bool {
	return wininput.DualMonitorPreview && s.live() && appsettings.SetMonitorSlot(s.base, control.ScreenEdge(edge), control.ScreenEdge(slot)) == nil
}

func (s *WorkspaceService) SetReviewedMonitorSlot(edge, slot string, reviewed []MonitorTile) bool {
	return reviewedSlot(s.MonitorMap(edge), reviewed, slot) && s.SetMonitorSlot(edge, slot)
}

// MonitorMap exposes geometry only for the settings diagram. The agent still
// checks the actual capture geometry on every admission and display change.
func (s *WorkspaceService) MonitorMap(edge string) []MonitorTile {
	if !s.live() || !wininput.DualMonitorPreview {
		return nil
	}
	if native, err := new(wininput.Platform).SplitScreens(s.ctx); err == nil {
		if len(native) != 2 {
			return nil
		}
		side := control.ScreenEdge(edge)
		tiles := monitorTiles([2]control.MonitorRect{native[0].Rect, native[1].Rect}, side)
		for i, t := range tiles {
			if t.Slot == "" {
				continue
			}
			display := boundaryDisplay(native, side, control.ScreenEdge(t.Slot))
			if display == nil {
				return nil
			}
			tiles[i].Review = display.Review
		}
		return tiles
	}
	if runtime.GOOS == "windows" || wininput.IsWaylandSession() {
		return nil
	}
	app := application.Get()
	if app == nil || app.Screen == nil {
		return nil
	}
	screens := app.Screen.GetAll()
	if len(screens) != 2 {
		return nil
	}
	var pair [2]control.MonitorRect
	for i, screen := range screens {
		if screen == nil {
			return nil
		}
		b := screen.Bounds
		if b.Width < 3 || b.Height < 3 || b.Width > 65535 || b.Height > 65535 || b.X < -131072 || b.X > 131072 || b.Y < -131072 || b.Y > 131072 {
			return nil
		}
		pair[i] = control.MonitorRect{Left: int32(b.X), Top: int32(b.Y), Width: int32(b.Width), Height: int32(b.Height)}
	}
	return monitorTiles(pair, control.ScreenEdge(edge))
}

func (s *WorkspaceService) BoundaryScreen(edge string) *BoundaryDisplay {
	side := control.ScreenEdge(edge)
	if !s.live() || !side.Valid() {
		return nil
	}
	screens, err := new(wininput.Platform).SplitScreens(s.ctx)
	if err != nil {
		if runtime.GOOS == "windows" || wininput.IsWaylandSession() {
			return &BoundaryDisplay{}
		}
		return nil
	}
	var slot control.ScreenEdge
	if len(screens) == 2 && wininput.DualMonitorPreview {
		slot, err = appsettings.MonitorSlot(s.base, side)
		if err != nil {
			return &BoundaryDisplay{}
		}
	}
	if d := boundaryDisplay(screens, side, slot); d != nil {
		return d
	}
	return &BoundaryDisplay{}
}
