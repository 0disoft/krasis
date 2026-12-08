//go:build !linux

package wininput

import (
	"context"

	"github.com/0disoft/krasis/internal/control"
)

func OpenWaylandPointer(context.Context, control.ScreenEdge, int32, func(bool), ...control.EdgeSpan) (*WaylandPointer, error) {
	return nil, nil
}

func IsWaylandSession() bool { return false }
