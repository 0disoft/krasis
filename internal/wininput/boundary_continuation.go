package wininput

import (
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

const boundaryContinuityGap = 125 * time.Millisecond
const boundaryContinuityLifetime = 900 * time.Millisecond

// BoundaryContinuation carries one local gesture across an exact pair of
// sources. Only the native observer can establish continuity, and the
// replacement's own movement must still pass normal boundary admission.
type BoundaryContinuation struct {
	mu         sync.Mutex
	config     control.BoundaryConfig
	start, at  time.Time
	invalid    bool
	first      chan struct{}
	foreground func() bool
}

func (g *BoundaryContinuation) invalidate() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.invalid = true
}

func (g *BoundaryContinuation) recent(now, from time.Time) bool {
	return !from.IsZero() && !now.Before(from) && now.Sub(from) <= boundaryContinuityGap
}

func (g *BoundaryContinuation) observe(now time.Time, atEdge bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.invalid {
		return
	}
	previous := g.at
	if previous.IsZero() {
		previous = g.start
	}
	if !atEdge || !g.recent(now, previous) || now.Sub(g.start) >= boundaryContinuityLifetime {
		g.invalid = true
		return
	}
	if g.at.IsZero() {
		close(g.first)
	}
	g.at = now
}

// Current is only a pre-stop hint. It conveys no lease authority.
func (g *BoundaryContinuation) Current() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.invalid && g.recent(time.Now(), g.at)
}

func (g *BoundaryContinuation) StartedAt() time.Time { return g.start }

func (g *BoundaryContinuation) Matches(config control.BoundaryConfig) bool {
	return g.config == config
}

// Confirm consumes the gesture only on new, outward physical movement. A
// changed geometry, desktop, foreground, gap or interrupted motion requires
// an ordinary rearm. This check never emits or injects movement.
func (g *BoundaryContinuation) Confirm(config control.BoundaryConfig, now time.Time, action control.InputAction, normal int32, height control.EdgeHeight) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.invalid {
		return false
	}
	g.invalid = true
	delta, _ := config.Edge.Axis(action.DeltaX, action.DeltaY)
	return g.config == config && action.Kind == control.InputPointerMove && delta != 0 &&
		(delta < 0) == config.Edge.Low() && atPhysicalEdge(config, normal) &&
		height != 0 && config.AllowsEntryHeight(height) && g.recent(now, g.at) &&
		now.Sub(g.start) < boundaryContinuityLifetime && g.foreground()
}

func atPhysicalEdge(config control.BoundaryConfig, normal int32) bool {
	origin, size := config.AxisBounds()
	if !config.Edge.Low() {
		origin += size - 1
	}
	return normal == origin
}
