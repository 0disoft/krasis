//go:build !windows

package wininput

import (
	"context"

	"github.com/0disoft/krasis/internal/control"
)

func WatchBoundaryContinuation(context.Context, control.BoundaryConfig, control.BoundaryIntent) *BoundaryContinuation {
	return nil
}
