package workspacehost

import (
	"encoding/json"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

type MonitorTile struct {
	Review string `json:"review,omitempty"`
	Left   int32  `json:"left"`
	Top    int32  `json:"top"`
	Width  int32  `json:"width"`
	Height int32  `json:"height"`
	Slot   string `json:"slot"`
	Auto   bool   `json:"auto"`
}

func monitorTiles(pair [2]control.MonitorRect, edge control.ScreenEdge) []MonitorTile {
	tiles := make([]MonitorTile, 2)
	for i, r := range pair {
		tiles[i] = MonitorTile{Left: r.Left, Top: r.Top, Width: r.Width, Height: r.Height}
	}
	enabled := false
	for _, slot := range []control.ScreenEdge{"LEFT", "RIGHT", "TOP", "BOTTOM"} {
		if i, ok := control.SelectMonitorEdge(pair, edge, slot); ok {
			tiles[i].Slot = string(slot)
			enabled = true
		}
	}
	if !enabled {
		return nil
	}
	if i, ok := control.SelectMonitorEdge(pair, edge, ""); ok {
		tiles[i].Auto = true
	}
	return tiles
}

// Decline a stale choice after docking or a DPI change. Enumeration order
// can change without a change in geometry.
func reviewedSlot(current, reviewed []MonitorTile, slot string) bool {
	if len(current) < 2 || len(current) > 16 || len(current) != len(reviewed) {
		return false
	}
	key := func(t MonitorTile) MonitorTile {
		if (slot == "" && !t.Auto) || (slot != "" && t.Slot != slot) {
			t.Review = ""
		}
		return t
	}
	seen := map[MonitorTile]bool{}
	for _, tile := range reviewed {
		tile = key(tile)
		if seen[tile] {
			return false
		}
		seen[tile] = true
	}
	for _, tile := range current {
		tile = key(tile)
		if !seen[tile] {
			return false
		}
		delete(seen, tile)
	}
	for _, tile := range current {
		if slot == "" && tile.Auto || slot != "" && tile.Slot == slot {
			return true
		}
	}
	return false
}

// BoundaryDisplay contains only the edge's visible desktop units. The
// opaque review key avoids sending monitor IDs or OS handles to the webview.
type BoundaryDisplay struct {
	Width    int32  `json:"width"`
	Height   int32  `json:"height"`
	Scale    uint32 `json:"scale"`
	Rotation uint16 `json:"rotation"`
	Review   string `json:"review"`
}

func boundaryDisplay(screens []v1.Screen, edge, slot control.ScreenEdge) *BoundaryDisplay {
	var screen v1.Screen
	if len(screens) == 2 && slot != "" {
		i, ok := control.SelectMonitorEdge([2]control.MonitorRect{screens[0].Rect, screens[1].Rect}, edge, slot)
		if !ok || !screens[i].Valid() || screens[0].Physical == screens[1].Physical {
			return nil
		}
		screen = screens[i]
	} else {
		var err error
		screen, err = v1.ExteriorScreen(screens, edge)
		if err != nil {
			return nil
		}
	}
	raw, _ := json.Marshal(screen)
	return &BoundaryDisplay{Width: screen.Rect.Width, Height: screen.Rect.Height, Scale: screen.ScaleMilli, Rotation: screen.Rotation, Review: v1.SeedID("screen-review", string(edge)+string(raw))}
}
