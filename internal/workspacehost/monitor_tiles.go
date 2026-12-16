package workspacehost

import "github.com/0disoft/krasis/internal/control"

type MonitorTile struct {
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
