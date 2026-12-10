package wininput

import (
	"context"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
)

func restoreCursorHeight(ctx context.Context, port application.CursorPositionPort, height control.EdgeHeight, top, size int32) error {
	if height == 0 {
		return nil
	}
	y, err := height.Coordinate(top, size)
	if err != nil {
		return err
	}
	x, previousY, err := port.CursorPosition(ctx)
	if err != nil {
		return err
	}
	if monitor, ok := ctx.Value(returnMonitorKey{}).(control.MonitorRect); ok && !monitor.Contains(x, previousY) {
		return nil
	}
	if control.VerticalReturnFromContext(ctx) {
		return port.SetCursorPosition(ctx, y, previousY)
	}
	return port.SetCursorPosition(ctx, x, y)
}

func monitorBoundaryPosition(monitor control.MonitorRect, vertical bool, x, y int32) (int32, control.EdgeHeight) {
	if vertical {
		return y, control.NormalizeEdgeHeight(x, monitor.Left, monitor.Width)
	}
	return x, control.NormalizeEdgeHeight(y, monitor.Top, monitor.Height)
}
