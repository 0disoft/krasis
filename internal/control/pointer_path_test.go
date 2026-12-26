package control

import (
	"math/rand/v2"
	"testing"
)

func TestPointerPathClampsEveryStep(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 42))
	rect := MonitorRect{Left: -1920, Top: -40, Width: 1920, Height: 1080}
	for range 100 {
		var p PointerPath
		x, y := rng.Int32N(rect.Width)+rect.Left, rng.Int32N(rect.Height)+rect.Top
		wx, wy := x, y
		for i := range 200 {
			dx, dy := rng.Int32N(2000)-1000, rng.Int32N(400)-200
			if dx == 0 && dy == 0 {
				dx = 1
			}
			a := InputAction{Kind: InputPointerMove, DeltaX: dx, DeltaY: dy}
			e := InputEnvelope{SessionID: "a", Epoch: "b", Sequence: uint64(i + 1)}
			if !p.Append(rect, e, a) {
				t.Fatal(i)
			}
			wx = max(rect.Left, min(rect.Left+rect.Width-1, wx+dx))
			wy = max(rect.Top, min(rect.Top+rect.Height-1, wy+dy))
			if ax, ay, ok := p.Target(rect, x, y); !ok || ax != wx || ay != wy {
				t.Fatal(i, ax, ay, wx, wy)
			}
		}
	}
}

func TestPointerPathConcat(t *testing.T) {
	rect := MonitorRect{Left: -12, Top: -7, Width: 33, Height: 17}
	var first, second, all PointerPath
	for i, d := range [][2]int32{{80, -40}, {-17, 3}, {9, 45}, {-2, -4}} {
		p := &first
		if i >= 2 {
			p = &second
		}
		e := InputEnvelope{SessionID: "s", Epoch: "e", Sequence: uint64(i + 1)}
		a := InputAction{Kind: InputPointerMove, DeltaX: d[0], DeltaY: d[1]}
		if !p.Append(rect, e, a) || !all.Append(rect, e, a) {
			t.Fatal(i)
		}
	}
	if !first.Concat(second) || first.Count() != 4 || first.Concat(second) {
		t.Fatal("order")
	}
	for x := rect.Left; x < rect.Left+rect.Width; x++ {
		for y := rect.Top; y < rect.Top+rect.Height; y++ {
			ax, ay, a := first.Target(rect, x, y)
			bx, by, b := all.Target(rect, x, y)
			if !a || !b || ax != bx || ay != by {
				t.Fatal(x, y, ax, ay, bx, by)
			}
		}
	}
}
