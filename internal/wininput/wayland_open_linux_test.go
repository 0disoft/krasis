package wininput

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

func TestWaylandParentCancellationLetsCapturePauseBeforeHelperExit(t *testing.T) {
	imagePath := filepath.Join(t.TempDir(), "capture")
	if err := os.WriteFile(imagePath, []byte(`#!/bin/sh
printf 'ready 1920 1080\n'
while IFS= read -r command; do
    case "$command" in
        enable) printf 'enabled 0 0\n';;
        pause) printf 'paused 0 0\n';;
        *) exit 1;;
    esac
done
`), 0700); err != nil {
		t.Fatal(err)
	}
	image, err := os.Open(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	pointer, err := openWaylandPointer(parent, image, control.ScreenEdgeRight, 32, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer pointer.Close()
	err = pointer.RunWithBoundary(parent, nil, nil, func() {
		cancel()
		// Give the subprocess watcher a chance to react before asking it to pause.
		select {
		case <-pointer.Done():
		case <-time.After(100 * time.Millisecond):
		}
	})
	if err != context.Canceled {
		t.Fatalf("capture retirement returned %v", err)
	}
	select {
	case <-pointer.Done():
		t.Fatal("the helper exited before the capture owner closed it")
	default:
	}
}

func TestWaylandDistinguishesExpiredPermissionFromOtherPreparationFailures(t *testing.T) {
	for _, inputCapture := range []bool{true, false} {
		for _, pending := range []bool{true, false} {
			timeout := make(chan time.Time, 1)
			events := make(chan pointerMessage, 1)
			if pending {
				events <- pointerMessage{kind: "permission_pending"}
			} else {
				timeout <- time.Now()
			}
			permission := func(waiting bool) {
				if waiting {
					timeout <- time.Now()
				}
			}
			var err error
			if inputCapture {
				pointer := &WaylandPointer{events: events}
				err = pointer.waitForWaylandReady(t.Context(), timeout, permission)
			} else {
				receiver := &WaylandReceiver{messages: events}
				err = receiver.waitForWaylandReady(t.Context(), timeout, permission)
			}
			if err == nil || (err == ErrWaylandPermissionExpired) != pending {
				t.Fatalf("capture=%v pending=%v: %v", inputCapture, pending, err)
			}
		}
	}
}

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
