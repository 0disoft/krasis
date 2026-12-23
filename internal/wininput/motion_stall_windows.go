//go:build windows

package wininput

import (
	"context"
	"sync/atomic"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/inputdesktop"
)

type installedMotionPort struct {
	nativeInjectionPort
	scope *inputdesktop.Scope
	stall motionStall
}

// NewInstalledMotionPort is for the authenticated native worker only. Scope.Do
// still owns each operation, including the actual cursor readback in its ACK.
func NewInstalledMotionPort(scope *inputdesktop.Scope) application.InputPort {
	return &installedMotionPort{
		nativeInjectionPort: nativeInjectionPort{placementProbes: &atomic.Uint32{}},
		scope:               scope,
	}
}

func (p *installedMotionPort) CursorEntryVerified() {
	if p.scope.DiagnosticDesktop() == inputdesktop.DesktopDefault {
		p.stall.entered()
	}
}

func (p *installedMotionPort) MoveUnpressed(ctx context.Context, dx, dy int32) error {
	if ctx == nil || ctx.Err() != nil || dx == 0 && dy == 0 || p.scope.DiagnosticDesktop() != inputdesktop.DesktopDefault {
		return p.Move(ctx, dx, dy)
	}
	return p.stall.move(func() error { return p.Move(ctx, dx, dy) }, func() (bool, error) {
		return p.directMotion(ctx, dx, dy)
	})
}

func (p *installedMotionPort) directMotion(ctx context.Context, dx, dy int32) (bool, error) {
	// A confined cursor can belong to a relative-input application. Preserve
	// its normal motion semantics, as well as local physical button drags.
	var clip cursorBounds
	if !readCursorBounds(&clip) {
		return false, nil
	}
	g := readPlacementGeometry()
	if g.Width <= 0 || g.Height <= 0 || clip.Left != g.Left || clip.Top != g.Top ||
		int64(clip.Right) != int64(g.Left)+int64(g.Width) || int64(clip.Bottom) != int64(g.Top)+int64(g.Height) {
		return false, nil
	}
	for _, key := range [...]uintptr{1, 2, 4, 5, 6} { // left, right, middle, X1, X2
		if lockKeyHeld(key) {
			return false, nil
		}
	}
	x, y, err := p.CursorPosition(ctx)
	if err != nil {
		return false, nil // No write attempted. Move rechecks cancellation.
	}
	return true, p.SetCursorPosition(ctx, motionCoordinate(x, dx, clip.Left, clip.Right), motionCoordinate(y, dy, clip.Top, clip.Bottom))
}
