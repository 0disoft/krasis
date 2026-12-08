package wininput

import (
	"fmt"
	"testing"

	"github.com/0disoft/krasis/internal/control"
)

func TestPartialEdgeReturnRejectsOutsideAndKeepsLeaseWhileSliding(t *testing.T) {
	local := control.EdgeSpan{Start: 20, End: 70}
	remote := control.EdgeSpan{Start: 40, End: 95}
	for _, edge := range []control.ScreenEdge{control.ScreenEdgeRight, control.ScreenEdgeLeft, control.ScreenEdgeBottom, control.ScreenEdgeTop} {
		t.Run(string(edge), func(t *testing.T) {
			a := newInputAdapter()
			a.SetReturnEdgeSpan(local)
			const left, width, top, height = -360, 1920, -200, 1080
			a.setReturnGeometry(top, height)
			owner := control.ReturnIntent{SessionID: "s", Epoch: "e"}
			if err := a.ArmReturn(owner, edge); err != nil {
				t.Fatal(err)
			}
			normal, along := edge.Axis(left, top)
			extent, span := edge.Axis(width, height)
			destinationBoundary := normal
			if edge.Low() {
				destinationBoundary += extent - 1
			}
			lo, hi, _ := local.PixelBounds(span)
			move := func(n, a1 int32) {
				t.Helper()
				x, y := edge.Point(n, along+a1)
				if err := a.observeReturnPosition(x, left, width, y); err != nil {
					t.Fatal(err)
				}
			}
			assertNoReturn := func() {
				t.Helper()
				select {
				case got := <-a.ReturnIntents():
					t.Fatal("returned out of band or during pressed input", got)
				default:
				}
			}
			move(normal+extent/2, lo)
			move(destinationBoundary, lo-1)
			move(destinationBoundary, hi+1)
			assertNoReturn()
			btn := control.PressedToken{Kind: control.PressedMouseButton, Code: 1}
			if err := a.recordReturnInput(btn, true); err != nil {
				t.Fatal(err)
			}
			move(destinationBoundary, lo)
			assertNoReturn()
			if err := a.recordReturnInput(btn, false); err != nil {
				t.Fatal(err)
			}
			move(destinationBoundary, lo)
			select {
			case got := <-a.ReturnIntents():
				if got.SessionID != owner.SessionID || got.Epoch != owner.Epoch || !local.Contains(got.Height) {
					t.Fatal("bad return payload", got)
				}
				h, ok := (control.EdgeOverlap{Local: remote, Remote: local}).FromRemote(got.Height)
				if !ok || !remote.Contains(h) {
					t.Fatal("mapped outside origin band", h)
				}
				actual, err := h.Coordinate(0, 2560)
				start, _, _ := remote.PixelBounds(2560)
				if err != nil || actual < start || actual > start+1 {
					t.Fatal("returned away from agreed origin endpoint", actual, start, err)
				}
			default:
				t.Fatal("missed return after sliding into segment")
			}
		})
	}
}

func TestWaylandPartialEdgeReleaseAndReturnUsesConfiguredAxis(t *testing.T) {
	for _, edge := range []control.ScreenEdge{control.ScreenEdgeRight, control.ScreenEdgeBottom} {
		commands := &pointerCommands{}
		band := control.EdgeSpan{Start: 20, End: 65}
		p := &WaylandPointer{input: commands, edge: edge, band: band, size: DisplayGeometry{Width: 1920, Height: 1080}, rearm: 32}
		d, err := control.NewBoundaryDetector(control.BoundaryConfig{Edge: edge, EdgeSpan: band, ScreenWidth: 1920, ScreenHeight: 1080, RearmDistance: 32})
		if err != nil {
			t.Fatal(err)
		}
		b, err := control.NewBoundaryIntentEmitter(d)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.observe(nil, b, pointerMessage{kind: "edge", x: 1, y: 4}); err != nil {
			t.Fatal(err)
		}
		if commands.String() != "release 1 4\n" || p.id != 0 {
			t.Fatal("outside barrier was retained", commands.String())
		}
		_, along := edge.Axis(p.size.Width, p.size.Height)
		lo, hi, _ := band.PixelBounds(along)
		if err := p.observe(nil, b, pointerMessage{kind: "edge", x: 2, y: int64(lo)}); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-b.Intents():
			if !band.Contains(got.Height) || got.Edge != edge {
				t.Fatal(got)
			}
		default:
			t.Fatal("inside crossing was not offered")
		}
		if err := p.Activate(); err != nil {
			t.Fatal(err)
		}
		returnHeight, ok := band.Capture(control.NormalizeEdgeHeight(hi, 0, along), along)
		if !ok {
			t.Fatal(hi)
		}
		p.DeactivateProfile(control.WithEdgeHeight(t.Context(), returnHeight))
		if want := fmt.Sprintf("release 1 4\ngrant 2\nrelease 2 %d\n", hi); commands.String() != want {
			t.Fatalf("expected %q, got %q", want, commands.String())
		}
	}
}
