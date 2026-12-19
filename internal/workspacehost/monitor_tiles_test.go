package workspacehost

import (
	"github.com/0disoft/krasis/internal/control"
	"testing"
)

func TestDisplayMapExcludesLocalSeams(t *testing.T) {
	left := control.MonitorRect{Left: -1920, Width: 1920, Height: 1080}
	right := control.MonitorRect{Width: 2560, Height: 1440}
	for _, p := range [][2]control.MonitorRect{{left, right}, {right, left}} {
		tiles := monitorTiles(p, "RIGHT")
		if len(tiles) != 2 {
			t.Fatal(tiles)
		}
		for _, tile := range tiles {
			if tile.Left < 0 && (tile.Slot != "" || tile.Auto) || tile.Left == 0 && (tile.Slot != "RIGHT" || !tile.Auto) {
				t.Fatal(tile)
			}
		}
		for _, tile := range monitorTiles(p, "TOP") {
			if tile.Auto || tile.Slot == "" {
				t.Fatal("tied edge", tile)
			}
		}
	}
	if monitorTiles([2]control.MonitorRect{left, left}, "RIGHT") != nil {
		t.Fatal("mirrored displays")
	}
}

func TestReviewedSlotRejectsStaleTopology(t *testing.T) {
	a := MonitorTile{Left: -1920, Width: 1920, Height: 1080}
	b := MonitorTile{Width: 2560, Height: 1440, Slot: "RIGHT", Auto: true}
	seen := []MonitorTile{a, b}
	if !reviewedSlot([]MonitorTile{b, a}, seen, "RIGHT") || !reviewedSlot(seen, seen, "") || reviewedSlot(seen, seen, "LEFT") {
		t.Fatal()
	}
	b.Width = 1280
	if reviewedSlot([]MonitorTile{a, b}, seen, "RIGHT") || reviewedSlot(nil, seen, "RIGHT") {
		t.Fatal("applied stale map")
	}
}

func TestMixedScaleHotplugAndCrossingCoordinates(t *testing.T) {
	// Model 1920x1080 at 125% and 2560x1440 at 150% in logical units.
	for _, tc := range []struct{ width, height, scale int32 }{{1920, 1080, 125}, {2560, 1440, 150}} {
		w, h := (tc.width*100+tc.scale/2)/tc.scale, (tc.height*100+tc.scale/2)/tc.scale
		for _, edge := range []control.ScreenEdge{"LEFT", "RIGHT", "TOP", "BOTTOM"} {
			a := control.MonitorRect{Width: w, Height: h}
			b := control.MonitorRect{Width: 1920, Height: 1080}
			if edge.Vertical() {
				a.Top = -h
			} else {
				a.Left = -w
			}
			pair := [2]control.MonitorRect{a, b}
			tiles := monitorTiles(pair, edge)
			if len(tiles) != 2 || !reviewedSlot(monitorTiles([2]control.MonitorRect{b, a}, edge), tiles, string(edge)) {
				t.Fatal(tc, edge, tiles)
			}
			if reviewedSlot(tiles[:1], tiles, string(edge)) {
				t.Fatal("unplug accepted")
			}
			pair[0].Width--
			if reviewedSlot(monitorTiles(pair, edge), tiles, string(edge)) {
				t.Fatal("scale change accepted")
			}
			for _, from := range []int{0, 1} {
				src, dst := tiles[from], tiles[1-from]
				start, span, to, extent := src.Top, src.Height, dst.Top, dst.Height
				if edge.Vertical() {
					start, span, to, extent = src.Left, src.Width, dst.Left, dst.Width
				}
				for pos := start; pos < start+span; pos++ {
					y, err := control.NormalizeEdgeHeight(pos, start, span).Coordinate(to, extent)
					if err != nil || y < to || y >= to+extent {
						t.Fatal(edge, pos, y, err)
					}
					back, err := control.NormalizeEdgeHeight(y, to, extent).Coordinate(start, span)
					if err != nil || back < pos-1 || back > pos+1 {
						t.Fatal(edge, pos, back, err)
					}
				}
			}
		}
	}
}
