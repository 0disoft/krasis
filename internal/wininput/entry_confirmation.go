package wininput

import (
	"context"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
)

// firstPosition is private to the input runtime. Session setup and teardown
// install/remove the tracker outside the lifetime of its input callbacks.
type firstPosition struct {
	rect             control.MonitorRect
	x, y             int32
	active, verified bool
	port             application.CursorPositionPort
}

func (a *InputAdapter) BeginEntryConfirmation() (func(), error) {
	if a == nil || a.entry == nil || a.first != nil {
		return nil, ErrCursorEntryState
	}
	p, ok := a.injection.(application.CursorPositionPort)
	if a.injection == nil {
		p, ok = defaultEntryPort()
	}
	if !ok {
		return nil, ErrUnsupportedInput
	}
	a.first = &firstPosition{port: p}
	return func() { a.first = nil }, nil
}

func (f *firstPosition) start(s *cursorEntryState) {
	f.rect = s.rect
	f.x, f.y = s.enteredX, s.enteredY
	f.active = true
	f.verified = false
}
func (f *firstPosition) check(ctx context.Context) error {
	if !f.active || !f.rect.Contains(f.x, f.y) {
		return ErrCursorEntryState
	}
	x, y, e := f.port.CursorPosition(ctx)
	if e != nil {
		return e
	}
	if x != f.x || y != f.y {
		return application.ErrCursorEntryMismatch
	}
	return ctx.Err()
}
func (a *InputAdapter) VerifyEntryPosition(ctx context.Context) error {
	f := a.first
	if f == nil || f.verified {
		return ErrCursorEntryState
	}
	if err := f.check(ctx); err != nil {
		return err
	}
	f.verified = true
	return nil
}
func (a *InputAdapter) beforeButton(ctx context.Context, t control.PressedToken) error {
	f := a.first
	if f == nil || !f.active || t.Kind != control.PressedMouseButton {
		return nil
	}
	if !f.verified {
		return ErrCursorEntryState
	}
	// The pointer may have moved locally during the confirmation round trip.
	if e := f.check(ctx); e != nil {
		return e
	}
	f.active = false
	return nil
}
func addWithin(x, delta, left, width int32) int32 {
	return int32(max(int64(left), min(int64(left)+int64(width)-1, int64(x)+int64(delta))))
}

// Apply the captured deltas against the last confirmed target. Never take a
// local cursor warp during handoff as the new origin. No retries on failure.
func (a *InputAdapter) moveBeforeClick(ctx context.Context, dx, dy int32) error {
	f := a.first
	r := f.rect
	if f.verified || !r.Contains(f.x, f.y) {
		return ErrCursorEntryState
	}
	x, y := addWithin(f.x, dx, r.Left, r.Width), addWithin(f.y, dy, r.Top, r.Height)
	if port, ok := f.port.(application.CursorPlacementPort); ok {
		placement, e := port.PlaceCursor(ctx, x, y)
		if e != nil {
			return e
		}
		if placement.TargetX != x || placement.TargetY != y || placement.X != x || placement.Y != y {
			return application.ErrCursorEntryMismatch
		}
	} else {
		if e := f.port.SetCursorPosition(ctx, x, y); e != nil {
			return e
		}
		px, py, e := f.port.CursorPosition(ctx)
		if e != nil {
			return e
		}
		if px != x || py != y {
			return application.ErrCursorEntryMismatch
		}
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	f.x, f.y = x, y
	return a.observeReturnPosition(x, r.Left, r.Width, y)
}
