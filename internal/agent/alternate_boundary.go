package agent

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/wininput"
)

const alternateBoundaryFreshness = 750 * time.Millisecond

type AlternateBoundary struct {
	Config control.BoundaryConfig
	Portal bool
	Route  func(func(func()) bool)
}

type alternateBoundaryObserver struct {
	primary  wininput.BoundaryObserver
	watch    *control.BoundaryIntentEmitter
	main     control.BoundaryConfig
	settings AlternateBoundary
}

func newAlternateBoundaryObserver(primary wininput.BoundaryObserver, main control.BoundaryConfig, settings AlternateBoundary) (*alternateBoundaryObserver, error) {
	if settings.Config.Edge == main.Edge || settings.Route == nil {
		return nil, control.ErrInvalidBoundaryConfig
	}
	detector, err := control.NewBoundaryDetector(settings.Config)
	if err != nil {
		return nil, err
	}
	watch, err := control.NewBoundaryIntentEmitter(detector)
	if err != nil {
		return nil, err
	}
	return &alternateBoundaryObserver{primary: primary, watch: watch, main: main, settings: settings}, nil
}

func (b *alternateBoundaryObserver) VerticalBoundary() bool { return b.main.Edge.Vertical() }

func (b *alternateBoundaryObserver) Observe(action control.InputAction, normal int32) error {
	return b.ObserveHeight(action, normal, 0)
}

func (b *alternateBoundaryObserver) ObserveHeight(action control.InputAction, normal int32, height control.EdgeHeight) error {
	if !b.settings.Portal && height != 0 && action.Kind == control.InputPointerMove {
		main, target := b.main, b.settings.Config
		alongOrigin, alongSize := main.ScreenTop, main.ScreenHeight
		if main.Edge.Vertical() {
			alongOrigin, alongSize = main.ScreenLeft, main.ScreenWidth
		}
		if along, err := height.Coordinate(alongOrigin, alongSize); err == nil {
			x, y := main.Edge.Point(normal, along)
			position, coordinate := target.Edge.Axis(x, y)
			origin, extent := target.ScreenTop, target.ScreenHeight
			if target.Edge.Vertical() {
				origin, extent = target.ScreenLeft, target.ScreenWidth
			}
			// Secondary samples are only hints. Failure to enqueue one must
			// never interrupt the currently selected peer.
			_ = b.watch.ObserveHeight(action, position, control.NormalizeEdgeHeight(coordinate, origin, extent))
		}
	}
	return wininput.ObserveBoundaryHeight(b.primary, action, normal, height)
}

// The compositor has already released capture before sending this event.
// Rearm the independent detector from the compositor's inset release point.
func (b *alternateBoundaryObserver) ObserveAlternateEdge(height control.EdgeHeight) {
	if !b.settings.Portal || height == 0 || !height.Valid() {
		return
	}
	config := b.settings.Config
	origin, size := config.AxisBounds()
	normal, direction := origin, int32(-1)
	if !config.Edge.Low() {
		normal, direction = origin+size-1, 1
	}
	dx, dy := config.Edge.Point(direction, 0)
	_ = b.watch.ObserveHeight(control.InputAction{Kind: control.InputPointerMove, DeltaX: -dx, DeltaY: -dy}, normal-direction*config.RearmDistance, 0)
	_ = b.watch.ObserveHeight(control.InputAction{Kind: control.InputPointerMove, DeltaX: dx, DeltaY: dy}, normal, height)
}

func (b *alternateBoundaryObserver) run(ctx context.Context, runtime *application.SessionRuntime, source *wininput.SourceSession, gate peer.BoundaryAdmissionGate) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case intent := <-b.watch.Intents():
			fresh := func() bool {
				return ctx.Err() == nil && time.Since(intent.DecidedAt) <= alternateBoundaryFreshness
			}
			if !fresh() || runtime.LeaseWatch().State != control.StateLocal || source.PhysicalPressCount() != 0 {
				continue
			}
			if !b.settings.Portal {
				if gate == nil {
					continue
				}
				check, cancel := context.WithTimeout(ctx, alternateBoundaryFreshness)
				decision, err := gate.AdmitBoundary(check, intent)
				cancel()
				if err != nil || decision != peer.BoundaryAdmissionAllowed {
					continue
				}
			}
			b.settings.Route(func(stop func()) bool {
				called := false
				runtime.PauseIfLocal(func() {
					if fresh() && source.PhysicalPressCount() == 0 {
						called = true
						stop()
					}
				})
				return called
			})
		}
	}
}
