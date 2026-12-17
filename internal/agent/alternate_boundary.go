package agent

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/wininput"
)

const alternateBoundaryFreshness = 750 * time.Millisecond

type AlternateBoundary struct {
	Config     control.BoundaryConfig
	Portal     bool
	Continuous bool
	Route      func(control.BoundaryIntent, func(func()) bool, func() bool)
}

type alternateBoundaryObserver struct {
	primary  wininput.BoundaryObserver
	watch    *control.BoundaryIntentEmitter
	main     control.BoundaryConfig
	settings AlternateBoundary
	started  time.Time
	outward  bool
	brokenAt atomic.Int64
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
	return &alternateBoundaryObserver{primary: primary, watch: watch, main: main, settings: settings, started: time.Now()}, nil
}

func (b *alternateBoundaryObserver) VerticalBoundary() bool { return b.main.Edge.Vertical() }

func (b *alternateBoundaryObserver) Observe(action control.InputAction, normal int32) error {
	return b.ObserveHeight(action, normal, 0)
}

func (b *alternateBoundaryObserver) ObserveHeight(action control.InputAction, normal int32, height control.EdgeHeight) error {
	continuing := false
	// Key and button events have no edge coordinate. They still interrupt a
	// pending gesture and exclude pushes until the physical release.
	if _, _, discrete := action.PressedToken(); discrete && !b.settings.Portal {
		_ = b.watch.Observe(action, 0)
	} else if !b.settings.Portal && height != 0 && action.Kind == control.InputPointerMove {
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
			delta, _ := target.Edge.Axis(action.DeltaX, action.DeltaY)
			boundary, size := target.AxisBounds()
			if !target.Edge.Low() {
				boundary += size - 1
			}
			continuing = position == boundary && delta != 0 && (delta < 0) == target.Edge.Low()
			_ = b.watch.ObserveHeight(action, position, control.NormalizeEdgeHeight(coordinate, origin, extent))
		}
	}
	if b.settings.Continuous {
		if b.outward && !continuing {
			b.brokenAt.Store(time.Since(b.started).Nanoseconds())
		}
		b.outward = continuing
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
			b.settings.Route(intent, func(stop func()) bool {
				called := false
				runtime.PauseIfLocal(func() {
					if fresh() && source.PhysicalPressCount() == 0 {
						called = true
						stop()
					}
				})
				return called
			}, func() bool {
				return b.brokenAt.Load() > intent.DecidedAt.Sub(b.started).Nanoseconds()
			})
		}
	}
}
