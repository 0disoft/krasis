//go:build !linux

package wininput

import "context"

// The product runner exists on platforms where this backend is never opened.
type WaylandReceiver struct{ *InputAdapter }

func OpenWaylandReceiver(context.Context, DisplayGeometry, int32, func(bool)) (*WaylandReceiver, error) {
	return nil, ErrUnsupportedInput
}
func (*WaylandReceiver) Close()                {}
func (*WaylandReceiver) Done() <-chan struct{} { return nil }

func (*WaylandReceiver) ResetAfterSession() error { return nil }
