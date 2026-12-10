package residentagent

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/wininput"
)

// A geometry belongs to one product session. Returning to the old resolution
// does not revive an invalidated session; a fresh runner must construct it again.
func displayGeometryGuard(ctx context.Context, expected wininput.DisplayGeometry, read func() wininput.DisplayGeometry, stop func()) func() error {
	var invalid atomic.Bool
	return func() error {
		if invalid.Load() {
			return wininput.ErrDisplayGeometryChanged
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !expected.Valid() || read() != expected {
			if invalid.CompareAndSwap(false, true) {
				stop()
			}
			return wininput.ErrDisplayGeometryChanged
		}
		// Native reads can yield while another caller retires this geometry or
		// the session is canceled. A late matching result cannot revive either.
		if invalid.Load() {
			return wininput.ErrDisplayGeometryChanged
		}
		return ctx.Err()
	}
}

// Read the OS only from the session owner or a bounded watcher. The raw input
// path keeps its immutable monitor rectangle until the session retires.
func startDisplayGeometryWatch(ctx context.Context, check func() error) func() {
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-run.Done():
				return
			case <-tick.C:
				if check() != nil {
					return
				}
			}
		}
	}()
	return func() { cancel(); <-done }
}
