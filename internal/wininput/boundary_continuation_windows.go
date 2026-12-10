package wininput

import (
	"context"
	"runtime"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

// WatchBoundaryContinuation is a short-lived observer on the interactive
// desktop. It never registers Raw Input and never suppresses an event.
func WatchBoundaryContinuation(root context.Context, config control.BoundaryConfig, intent control.BoundaryIntent) *BoundaryContinuation {
	if intent.Edge != config.Edge || !atPhysicalEdge(config, intent.X) || intent.Height == 0 ||
		time.Since(intent.DecidedAt) >= boundaryContinuityGap {
		return nil
	}
	foreground := sourceWheelCaptureGetForeground()
	position, err := cursorPosition()
	if foreground == 0 || err != nil || !inputDesktopDefault() || sourceAnyInputPressed() {
		return nil
	}
	normal, _ := config.Edge.Axis(position.X, position.Y)
	if !atPhysicalEdge(config, normal) {
		return nil
	}
	ctx, cancel := context.WithDeadline(root, intent.DecidedAt.Add(boundaryContinuityLifetime))
	gesture := &BoundaryContinuation{
		config: config, start: intent.DecidedAt, first: make(chan struct{}),
		foreground: func() bool {
			return ctx.Err() == nil && sourceWheelCaptureGetForeground() == foreground && inputDesktopDefault()
		},
	}
	go func() {
		defer cancel()
		defer gesture.invalidate()
		runtime.LockOSThread()
		// Retire the thread (and its message queue) after removing the hooks.
		callbacks := &sourceHookCallbacks{
			keyboard: func(code int, message, data uintptr) uintptr {
				if code == hcAction {
					gesture.invalidate()
				}
				return callNextHook(code, message, data)
			},
			mouse: func(code int, message, pointer uintptr) uintptr {
				if code == hcAction && pointer != 0 {
					data := sourceMouseHookData(pointer)
					// Even a local synthetic cursor warp breaks continuity.
					gesture.observe(time.Now(), message == wmMouseMove && !isInjectedMouse(data) && data.Point == position)
				}
				return callNextHook(code, message, pointer)
			},
		}
		_ = runSourceHookPair(ctx, callbacks, nil)
	}()
	first := time.NewTimer(max(0, time.Until(intent.DecidedAt.Add(boundaryContinuityGap))))
	defer first.Stop()
	select {
	case <-gesture.first:
		return gesture
	case <-first.C:
	case <-ctx.Done():
	}
	cancel()
	return nil
}
