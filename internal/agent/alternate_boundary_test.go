package agent

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/wininput"
)

func TestAlternateBoundaryUsesBothPhysicalAxesWithoutChangingPrimary(t *testing.T) {
	main := control.BoundaryConfig{Edge: control.ScreenEdgeRight, ScreenLeft: -1600, ScreenTop: 100, ScreenWidth: 1600, ScreenHeight: 900, RearmDistance: 32, AvoidCorners: true}
	for _, edge := range []control.ScreenEdge{control.ScreenEdgeLeft, control.ScreenEdgeTop, control.ScreenEdgeBottom} {
		t.Run(string(edge), func(t *testing.T) {
			primary, _ := control.NewBoundaryDetector(main)
			emitter, _ := control.NewBoundaryIntentEmitter(primary)
			next := main
			next.Edge = edge
			next.EdgeSpan = control.EdgeSpan{Start: 25, End: 75}
			observer, err := newAlternateBoundaryObserver(emitter, main, AlternateBoundary{Config: next, Route: func(control.BoundaryIntent, func(func()) bool, func() bool) {}})
			if err != nil {
				t.Fatal(err)
			}
			ox, extent := next.AxisBounds()
			for _, along := range []control.EdgeHeight{control.NormalizeEdgeHeight(5, 0, 100), control.NormalizeEdgeHeight(50, 0, 100)} {
				ax, size := next.AxisBounds()
				normal, dx := ax, int32(-1)
				if !edge.Low() {
					normal, dx = ax+size-1, 1
				}
				alongOrigin, alongSize := next.ScreenTop, next.ScreenHeight
				if edge.Vertical() {
					alongOrigin, alongSize = next.ScreenLeft, next.ScreenWidth
				}
				coordinate, _ := along.Coordinate(alongOrigin, alongSize)
				x, y := edge.Point(normal, coordinate)
				moveX, moveY := edge.Point(dx, 0)
				err := observer.ObserveHeight(control.InputAction{Kind: control.InputPointerMove, DeltaX: moveX, DeltaY: moveY}, x, control.NormalizeEdgeHeight(y, main.ScreenTop, main.ScreenHeight))
				if err != nil {
					t.Fatal(err)
				}
			}
			select {
			case got := <-observer.watch.Intents():
				if got.Edge != edge || got.Height < 30000 || got.Height > 35000 ||
					(edge.Low() && got.X != ox) || (!edge.Low() && got.X != ox+extent-1) {
					t.Fatal(got)
				}
			default:
				t.Fatal("missing alternate intent")
			}
			if len(emitter.Intents()) != 0 {
				t.Fatal("alternate samples armed the primary")
			}
			observer.ObserveHeight(control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}, -1, 32768)
			if got := <-emitter.Intents(); got.Edge != main.Edge {
				t.Fatal(got)
			}
		})
	}
}

type alternateGate struct {
	decision peer.BoundaryAdmissionDecision
}

func (g alternateGate) AdmitBoundary(context.Context, control.BoundaryIntent) (peer.BoundaryAdmissionDecision, error) {
	return g.decision, nil
}

func TestAlternateBoundaryRequiresLocalLeaseAndNativeAdmission(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		portal   bool
		inbound  bool
		admitted bool
		want     bool
	}{
		{"windows local", false, false, true, true},
		{"windows pressed", false, false, false, false},
		{"windows inbound", false, true, true, false},
		{"portal released", true, false, true, true},
		{"portal inbound", true, true, true, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				main := control.BoundaryConfig{Edge: control.ScreenEdgeLeft, ScreenWidth: 1600, ScreenHeight: 900, RearmDistance: 32}
				target := main
				target.Edge = control.ScreenEdgeRight
				primary, _ := control.NewBoundaryDetector(main)
				emitter, _ := control.NewBoundaryIntentEmitter(primary)
				runtime, _ := application.NewSessionRuntime(noopEffects{}, newTestInput(false))
				if scenario.inbound {
					if _, err := runtime.GrantInbound(t.Context(), control.Event{Kind: control.EventInboundLeaseGranted, SessionID: "s", LeaseID: "l"}, "e", time.Now()); err != nil {
						t.Fatal(err)
					}
				}
				called := make(chan struct{}, 1)
				observer, err := newAlternateBoundaryObserver(emitter, main, AlternateBoundary{Config: target, Portal: scenario.portal,
					Route: func(_ control.BoundaryIntent, pause func(func()) bool, _ func() bool) {
						pause(func() { called <- struct{}{} })
					}})
				if err != nil {
					t.Fatal(err)
				}
				check := peer.BoundaryAdmissionAllowed
				if !scenario.admitted {
					check = peer.BoundaryAdmissionBlockedPressedInput
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				done := make(chan error, 1)
				go func() { done <- observer.run(ctx, runtime, &wininput.SourceSession{}, alternateGate{check}) }()
				if scenario.portal {
					observer.ObserveAlternateEdge(32768)
				} else if err := observer.ObserveHeight(control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}, 1599, 32768); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if (len(called) == 1) != scenario.want {
					t.Fatal("incorrect switch decision", len(called))
				}
				cancel()
				<-done
			})
		})
	}
}

func TestFourDeviceObserversRouteOnePhysicalEdgeAtATime(t *testing.T) {
	main := control.BoundaryConfig{Edge: "RIGHT", ScreenWidth: 1600, ScreenHeight: 900, RearmDistance: 32, AvoidCorners: true}
	primary, _ := control.NewBoundaryDetector(main)
	emitter, _ := control.NewBoundaryIntentEmitter(primary)
	target := main
	target.Edge = "LEFT"
	left, err := newAlternateBoundaryObserver(emitter, main, AlternateBoundary{Config: target, Route: func(control.BoundaryIntent, func(func()) bool, func() bool) {}})
	if err != nil {
		t.Fatal(err)
	}
	target.Edge = "TOP"
	top, err := newAlternateBoundaryObserver(left, main, AlternateBoundary{Config: target, Route: func(control.BoundaryIntent, func(func()) bool, func() bool) {}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		x, y, dx, dy int32
		edge         control.ScreenEdge
	}{{0, 450, -1, 0, "LEFT"}, {800, 0, 0, -1, "TOP"}, {1599, 450, 1, 0, "RIGHT"}} {
		if err := top.ObserveHeight(control.InputAction{Kind: control.InputPointerMove, DeltaX: tc.dx, DeltaY: tc.dy}, tc.x, control.NormalizeEdgeHeight(tc.y, 0, 900)); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, watch := range []*control.BoundaryIntentEmitter{emitter, left.watch, top.watch} {
			select {
			case intent := <-watch.Intents():
				count++
				if intent.Edge != tc.edge {
					t.Fatal(intent)
				}
			default:
			}
		}
		if count != 1 {
			t.Fatal("expected one route", tc.edge, count)
		}
	}
}

func TestAlternateGestureIgnoresHeldInput(t *testing.T) {
	for _, mode := range []string{"double", "hold"} {
		for _, input := range []struct {
			down, up control.InputActionKind
			code     uint32
		}{
			{control.InputKeyDown, control.InputKeyUp, 30},
			{control.InputButtonDown, control.InputButtonUp, 1},
		} {
			t.Run(mode+"/"+string(input.down), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					main := control.BoundaryConfig{Edge: control.ScreenEdgeLeft, ScreenWidth: 100, ScreenHeight: 100, RearmDistance: 12}
					target := main
					target.Edge, target.Gesture = control.ScreenEdgeRight, mode
					primary, err := control.NewBoundaryDetector(main)
					if err != nil {
						t.Fatal(err)
					}
					emitter, err := control.NewBoundaryIntentEmitter(primary)
					if err != nil {
						t.Fatal(err)
					}
					b, err := newAlternateBoundaryObserver(emitter, main, AlternateBoundary{Config: target, Route: func(control.BoundaryIntent, func(func()) bool, func() bool) {}})
					if err != nil {
						t.Fatal(err)
					}
					move := func(x, dx int32) {
						t.Helper()
						if err := b.ObserveHeight(control.InputAction{Kind: control.InputPointerMove, DeltaX: dx}, x, 32768); err != nil {
							t.Fatal(err)
						}
					}
					push := func() {
						if mode == "double" {
							move(70, -1)
						}
						time.Sleep(200 * time.Millisecond)
						move(99, 1)
					}
					if err := b.Observe(control.InputAction{Kind: input.down, Code: input.code}, 0); err != nil {
						t.Fatal(err)
					}
					move(99, 1)
					if err := b.Observe(control.InputAction{Kind: input.up, Code: input.code}, 0); err != nil {
						t.Fatal(err)
					}
					push()
					if len(b.watch.Intents()) != 0 {
						t.Fatal("a push while pressed counted toward the alternate gesture")
					}
					push()
					if len(b.watch.Intents()) != 1 || len(emitter.Intents()) != 0 || primary.PressedCount() != 0 {
						t.Fatal("expected only the fresh alternate gesture after release")
					}
				})
			})
		}
	}
}
