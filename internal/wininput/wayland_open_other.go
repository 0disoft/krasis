//go:build !linux

package wininput

import (
	"context"

	"github.com/0disoft/krasis/internal/control"
)

func OpenWaylandPointer(context.Context, control.ScreenEdge, int32, func(bool), ...control.EdgeSpan) (*WaylandPointer, error) {
	return nil, nil
}

func OpenWaylandPointerWithAlternate(context.Context, control.ScreenEdge, int32, control.EdgeSpan, func(bool), WaylandAlternate) (*WaylandPointer, error) {
	return nil, nil
}

func IsWaylandSession() bool { return false }
func OpenWaylandMonitor(context.Context, control.ScreenEdge, int32, control.EdgeSpan, func(bool), WaylandAlternate, control.ScreenEdge) (*WaylandPointer, error) {
	return nil, nil
}

func PackageCapture(ctx context.Context, report func(bool, string)) (context.Context, func(bool)) {
	return ctx, nil
}
func CapturePeer(ctx context.Context, _ string, _ bool) context.Context { return ctx }
func (*WaylandPointer) PauseForPackage(context.Context) bool            { return false }
