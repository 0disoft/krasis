package wininput

import (
	"context"
	"errors"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/handoff"
)

type DisplayGeometry struct {
	Count, Left, Top, Width, Height int32
	Monitors                        [2]control.MonitorRect
	DPI                             [2]uint32
}

func dualDisplayGeometry(monitors [2]control.MonitorRect, index int, dpi [2]uint32) DisplayGeometry {
	r := monitors[index]
	return DisplayGeometry{Count: 2, Left: r.Left, Top: r.Top, Width: r.Width, Height: r.Height, Monitors: monitors, DPI: dpi}
}

func (g DisplayGeometry) MonitorRect() control.MonitorRect {
	return control.MonitorRect{Left: g.Left, Top: g.Top, Width: g.Width, Height: g.Height}
}

var ErrDisplayGeometryChanged = errors.New("display geometry changed during input session")

func (g DisplayGeometry) Valid() bool {
	if g.Width <= 2*cursorEntryInset || g.Height <= 2*cursorEntryInset {
		return false
	}
	if g.Count == 1 {
		return true
	}
	return g.Count == 2 && (g.MonitorRect() == g.Monitors[0] || g.MonitorRect() == g.Monitors[1]) &&
		g.Monitors[0].Valid() && g.Monitors[1].Valid()
}

// SetBoundaryGuard configures the immutable session geometry check before Run.
// It runs on admission/activation workers, never on low-level input callbacks.
func (h *SourceHook) SetBoundaryGuard(check func() error) { h.boundaryGuard = check }

type guardedSourceActivation struct {
	SourceActivation
	check            func() error
	beforeAuthorized func() bool // Live command scope only; never a retained proof.
	monitor          control.MonitorRect
}

func (s *guardedSourceActivation) Activate() error {
	return s.ActivateProfile(nil)
}

func (s *guardedSourceActivation) ActivateProfile(ctx context.Context) error {
	var err error
	if s.beforeAuthorized == nil || !s.beforeAuthorized() {
		stopBefore := handoff.CaptureSpan(ctx, handoff.CaptureBoundaryBefore)
		err = s.check()
		stopBefore()
		if err != nil {
			return err
		}
	}
	if capture, ok := s.SourceActivation.(SourceProfiledActivation); ok {
		err = capture.ActivateProfile(ctx)
	} else {
		err = s.SourceActivation.Activate()
	}
	if err != nil {
		return err
	}
	stopAfter := handoff.CaptureSpan(ctx, handoff.CaptureBoundaryAfter)
	err = s.check()
	stopAfter()
	if err != nil {
		s.DeactivateProfile(ctx)
		return err
	}
	return nil
}

type returnMonitorKey struct{}

func (s *guardedSourceActivation) DeactivateProfile(ctx context.Context) {
	if s.monitor.Valid() && control.EdgeHeightFromContext(ctx) != 0 {
		if s.check() != nil {
			ctx = control.WithEdgeHeight(ctx, 0)
		} else {
			ctx = context.WithValue(ctx, returnMonitorKey{}, s.monitor)
		}
	}
	if capture, ok := s.SourceActivation.(SourceProfiledDeactivation); ok {
		capture.DeactivateProfile(ctx)
	} else {
		s.SourceActivation.Deactivate()
	}
}

// SelectedPosition reports a session-local position, never an OS identifier.
func (g DisplayGeometry) SelectedPosition() (string, uint32) {
	if g.Count != 2 || !g.Valid() {
		return "", 0
	}
	for _, slot := range []control.ScreenEdge{"LEFT", "RIGHT", "TOP", "BOTTOM"} {
		if i, ok := control.SelectMonitorEdge(g.Monitors, slot, slot); ok && g.Monitors[i] == g.MonitorRect() {
			return string(slot), g.DPI[i]
		}
	}
	return "", 0
}
