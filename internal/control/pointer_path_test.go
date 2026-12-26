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
