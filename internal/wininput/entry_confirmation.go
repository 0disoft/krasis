package wininput

import (
	"context"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
)

// firstPosition is private to the input runtime. Session setup and teardown
// install/remove the tracker outside the lifetime of its input callbacks.
type firstPosition struct {
	rect                     control.MonitorRect
	x, y                     int32
	active, verified, latest bool
	every                    bool
	checkpoint, resume       *EntryCheckpoint
	port                     application.CursorPositionPort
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
	f.latest = false
	f.savePosition()
	f.verified = false
}
func (f *firstPosition) check(ctx context.Context) error {
	if (!f.active && !f.latest) || !f.rect.Contains(f.x, f.y) {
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

// Only a negotiated v4 probe may enable single-use confirmation for
// subsequent presses. Keep the last confirmed position after button-up.
func (a *InputAdapter) VerifyClickPosition(ctx context.Context) error {
	if err := a.VerifyEntryPosition(ctx); err != nil {
		return err
	}
	a.first.every = true
	return nil
}

// Drag moves retain native relative injection. Keep the position reported
// by that exact injection as the next click anchor, including button chords.
func (a *InputAdapter) rememberDrag(x, y int32) {
	if f := a.first; f != nil && f.every {
		f.x, f.y = x, y
		f.latest = true
		f.verified = false
	}
}

func (a *InputAdapter) beforeButton(ctx context.Context, t control.PressedToken) error {
	f := a.first
	if f == nil || (!f.active && !f.latest) || t.Kind != control.PressedMouseButton {
		return nil
	}
	if !f.verified {
		return ErrCursorEntryState
	}
	if f.every {
		f.verified = false
	}
	// The pointer may have moved locally during the confirmation round trip.
	if e := f.check(ctx); e != nil {
		return e
	}
	f.active = false
	f.latest = f.every
	if f.checkpoint != nil {
		*f.checkpoint = EntryCheckpoint{}
	}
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
	return a.placePosition(ctx, x, y)
}
func (a *InputAdapter) placePosition(ctx context.Context, x, y int32) error {
	f := a.first
	r := f.rect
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
	f.savePosition()
	return a.observeReturnPosition(x, r.Left, r.Width, y)
}

// Only the current connection supervisor may hand a verified position to
// its immediate sequential successor. No input or coordinates are persisted.
type EntryCheckpoint struct {
	rect control.MonitorRect
	x, y int32
}

func (a *InputAdapter) UseEntryCheckpoint(p, resume *EntryCheckpoint) {
	if a.first != nil {
		a.first.checkpoint = p
		a.first.resume = resume
	}
}
func (f *firstPosition) savePosition() {
	if f.checkpoint != nil {
		*f.checkpoint = EntryCheckpoint{f.rect, f.x, f.y}
	}
}
func (a *InputAdapter) resumePosition(rect control.MonitorRect, x, y int32) (int32, int32) {
	if a.first != nil && a.first.resume != nil {
		p := *a.first.resume
		a.first.resume = nil
		if p.rect == rect && rect.Contains(p.x, p.y) {
			return p.x, p.y
		}
	}
	return x, y
}

func (a *InputAdapter) MovePath(ctx context.Context, path control.PointerPath) error {
	f := a.first
	if f == nil || (f.active || f.every) && f.verified {
		return ErrCursorEntryState
	}
	x, y := f.x, f.y
	if !f.active && !f.latest {
		// A drag moves via the strict backend. Re-anchor only after button-up.
		var err error
		x, y, err = f.port.CursorPosition(ctx)
		if err != nil {
			return err
		}
	}
	x, y, ok := path.Target(f.rect, x, y)
	if !ok {
		return ErrDisplayGeometryChanged
	}
	if err := a.placePosition(ctx, x, y); err != nil {
		return err
	}
	f.latest = true
	return nil
}

func (a *InputAdapter) ReadMotionAnchor(ctx context.Context) (int32, int32, error) {
	f := a.first
	if f == nil || f.verified || !f.latest {
		return 0, 0, ErrCursorEntryState
	}
	x, y, err := f.port.CursorPosition(ctx)
	if err != nil {
		return 0, 0, err
	}
	if !f.rect.Contains(x, y) {
		return 0, 0, ErrDisplayGeometryChanged
	}
	f.x, f.y = x, y
	f.savePosition()
	return x, y, ctx.Err()
}
