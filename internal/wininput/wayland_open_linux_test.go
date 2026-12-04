package wininput

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestWaylandPermissionObservationEndsBeforeReadyOrOnCancellation(t *testing.T) {
	for _, exit := range []string{"ready", "cancel", "legacy"} {
		t.Run(exit, func(t *testing.T) {
			p := &WaylandPointer{rearm: 32, events: make(chan pointerMessage, 3)}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if exit != "legacy" {
				p.events <- pointerMessage{kind: "permission_pending"}
			}
			if exit == "ready" {
				p.events <- pointerMessage{kind: "permission_finished"}
			}
			if exit != "cancel" {
				p.events <- pointerMessage{kind: "ready", x: 1920, y: 1080}
			}
			timer := time.NewTimer(time.Second)
			defer timer.Stop()
			var reports []bool
			err := p.waitForWaylandReady(ctx, timer.C, func(pending bool) {
				reports = append(reports, pending)
				if pending && exit == "cancel" {
					cancel()
				}
			})
			if exit == "cancel" && !errors.Is(err, context.Canceled) || exit != "cancel" && (err != nil || p.size.Width != 1920) {
				t.Fatalf("wait: %v, size: %+v", err, p.size)
			}
			want := []bool{true, false}
			if exit == "legacy" {
				want = nil
			}
			if !slices.Equal(reports, want) {
				t.Fatalf("reports: %v, want %v", reports, want)
			}
		})
	}
}
