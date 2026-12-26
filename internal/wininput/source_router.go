package wininput

import (
	"errors"

	"github.com/0disoft/krasis/internal/control"
)

type BoundaryObserver interface {
	Observe(control.InputAction, int32) error
}

// BoundaryAxis tells native observers which independently configured coordinate
// is normal to the screen edge. Legacy observers use X.
func VerticalBoundary(boundary BoundaryObserver) bool {
	if oriented, ok := boundary.(interface{ VerticalBoundary() bool }); ok {
		return oriented.VerticalBoundary()
	}
	return false
}

var ErrBoundaryObserverPanic = errors.New("boundary observer panicked")

func routePhysicalAction(
	session *SourceSession,
	boundary BoundaryObserver,
	action control.InputAction,
	pointerX int32,
	height ...control.EdgeHeight,
) bool {
	if session == nil {
		return false
	}
	// The physical down/up decision and grant activation share one gate. In
	// particular a local down observed during REQUEST cannot acquire a remote up.
	session.physicalMu.Lock()
	defer session.physicalMu.Unlock()
	session.observePhysicalPress(action)
	if session.crossing.tracking && !session.Active() {
		session.crossing.observe(action)
	}
	if boundary != nil {
		var h control.EdgeHeight
		if len(height) != 0 {
			h = height[0]
		}
		if err := ObserveBoundaryHeight(boundary, action, pointerX, h); err != nil {
			if errors.Is(err, ErrBoundaryObserverPanic) {
				session.Abort(err)
				return false
			}
			if !errors.Is(err, control.ErrBoundaryIntentQueueFull) && session.Active() {
				session.Abort(err)
			}
			return false
		}
	}
	return session.Offer(action)
}

func observeBoundary(boundary BoundaryObserver, action control.InputAction, pointerX int32) (err error) {
	return ObserveBoundaryHeight(boundary, action, pointerX, 0)
}

// ObserveBoundaryHeight preserves legacy observers and the panic boundary.
func ObserveBoundaryHeight(boundary BoundaryObserver, action control.InputAction, pointerX int32, height control.EdgeHeight) (err error) {
	defer func() {
		if recover() != nil {
			err = ErrBoundaryObserverPanic
		}
	}()
	if positioned, ok := boundary.(interface {
		ObserveHeight(control.InputAction, int32, control.EdgeHeight) error
	}); ok {
		return positioned.ObserveHeight(action, pointerX, height)
	}
	return boundary.Observe(action, pointerX)
}

// The remote grant may still be refused. Never suppress local input or
// replay discrete events while waiting for it.
type entryMotion struct {
	tracking, invalid bool
	dx, dy            int32
}

func (s *SourceSession) BeginEntryMotion() {
	s.physicalMu.Lock()
	defer s.physicalMu.Unlock()
	s.crossing = entryMotion{tracking: true}
}
func (m *entryMotion) observe(a control.InputAction) {
	if a.Kind != control.InputPointerMove || a.Validate() != nil {
		m.invalid = true
		return
	}
	dx, dy := int64(m.dx)+int64(a.DeltaX), int64(m.dy)+int64(a.DeltaY)
	if dx > control.MaxInputDelta || dx < -control.MaxInputDelta || dy > control.MaxInputDelta || dy < -control.MaxInputDelta {
		m.invalid = true
		return
	}
	m.dx, m.dy = int32(dx), int32(dy)
}
