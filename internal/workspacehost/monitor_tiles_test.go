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
