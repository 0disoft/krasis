package wininput

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/cleanupresult"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/x11desktop"
)

func TestLinuxSourceRejectsOverlappingSetupBeforeOpeningX11(t *testing.T) {
	hook := NewSourceHook()
	hook.running = true // the first Run owns initialization, before desktop is set
	session, err := NewSourceSession(1, &recordingSourceSink{})
	if err != nil {
		t.Fatal(err)
	}
	err = hook.Run(context.Background(), session, nil)
	if err == nil || err.Error() != "source hook already running" || cleanupresult.Confirmed(err) {
		t.Fatal("overlapping setup inherited another owner's cleanup proof", err)
	}
	if !hook.running {
		t.Fatal("overlapping Run released original owner's fence")
	}
}

func TestLinuxSourceFailedClosedOwnerConfirmsNativeRetirement(t *testing.T) {
	if os.Getenv("KRASIS_X11_TEST") != "1" {
		t.Skip("requires isolated Xvfb; acquires native grabs")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	session, err := NewSourceSession(1, &recordingSourceSink{})
	if err != nil {
		t.Fatal(err)
	}
	hook := NewSourceHook()
	err = hook.Run(ctx, session, func() {
		if err := hook.ActivateProfile(ctx); err != nil {
			t.Fatal(err)
		}
		_ = hook.desktop.Close() // native failure, NOT parent cancellation
	})
	if !cleanupresult.Confirmed(err) || !errors.Is(err, net.ErrClosed) || ctx.Err() != nil || hook.Active() {
		t.Fatal("native failure or retirement proof lost", err)
	}
	probe, err := x11desktop.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	if err := probe.Grab(ctx); err != nil {
		t.Fatal("failed owner retained grab", err)
	}
	if err := probe.Ungrab(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxSourceCanceledClosedOwnerReleasesGrabsWithoutFault(t *testing.T) {
	if os.Getenv("KRASIS_X11_TEST") != "1" {
		t.Skip("requires isolated Xvfb; acquires keyboard and pointer grabs")
	}
	for _, active := range []bool{false, true} {
		t.Run(fmt.Sprint("active=", active), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			session, err := NewSourceSession(1, &recordingSourceSink{})
			if err != nil {
				t.Fatal(err)
			}
			hook := NewSourceHook()
			ready := false
			err = hook.Run(ctx, session, func() {
				ready = true
				if active {
					if err := hook.ActivateProfile(ctx); err != nil {
						t.Fatal(err)
					}
				}
				// Reproduce do(ctx)'s cancellation closure deterministically.
				_ = hook.desktop.Close()
				cancel()
			})
			if !ready {
				t.Fatalf("source setup failed before cancellation fixture: %v", err)
			}
			if err != context.Canceled {
				t.Fatalf("normal cancellation gained a cleanup failure: %v", err)
			}
			select {
			case err := <-session.faults:
				t.Fatalf("normal cancellation aborted the source: %v", err)
			default:
			}
			if hook.Active() {
				t.Fatal("capture remains active")
			}
			probeCtx, stop := context.WithTimeout(context.Background(), 2*time.Second)
			defer stop()
			probe, err := x11desktop.Open(probeCtx)
			if err != nil {
				t.Fatal(err)
			}
			defer probe.Close()
			if err := probe.Grab(probeCtx); err != nil {
				t.Fatalf("closed source retained a grab: %v", err)
			}
			if err := probe.Ungrab(probeCtx); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLinuxEmergencyReturnAllowsNextCrossing(t *testing.T) {
	if os.Getenv("KRASIS_X11_TEST") != "1" {
		t.Skip("requires isolated Xvfb")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d, err := x11desktop.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	keys := []uint32{scanCodeControl, scanCodeAlt, scanCodeLeftShift, scanCodeF12}
	for _, key := range keys {
		defer d.Key(context.Background(), key, false)
	}
	g := d.Dimensions()
	det, err := control.NewBoundaryDetector(control.BoundaryConfig{Edge: control.ScreenEdgeRight, ScreenWidth: g.Width, RearmDistance: 32})
	if err != nil {
		t.Fatal(err)
	}
	emitter, err := control.NewBoundaryIntentEmitter(det)
	if err != nil {
		t.Fatal(err)
	}
	s := startSourceSession(t, 16, &recordingSourceSink{})
	b, err := NewEmergencyBoundaryObserver(s, emitter)
	if err != nil {
		t.Fatal(err)
	}
	h := &SourceHook{desktop: d, session: s, root: ctx}
	if err = h.ActivateProfile(ctx); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if err = d.Key(ctx, key, true); err != nil {
			t.Fatal(err)
		}
	}
	tick := func() {
		t.Helper()
		if err := h.tickLocked(ctx, s, b); err != nil {
			t.Fatal(err)
		}
	}
	tick()
	select {
	case generation := <-s.LocalReturns():
		s.CompleteLocalReturn(generation)
	default:
		t.Fatal("no emergency return")
	}
	tick()
	if err := s.Activate(); err == nil {
		t.Fatal("activated with keys still held")
	}
	for _, key := range keys {
		if err = d.Key(ctx, key, false); err != nil {
			t.Fatal(err)
		}
	}
	if err = d.SetPosition(ctx, 0, 50); err != nil {
		t.Fatal(err)
	}
	tick()
	if err = d.SetPosition(ctx, g.Width-1, 50); err != nil {
		t.Fatal(err)
	}
	tick()
	select {
	case <-emitter.Intents():
	default:
		t.Fatalf("next crossing lost, source and boundary still track %d and %d pressed inputs", s.PhysicalPressCount(), det.PressedCount())
	}
	if err = s.Activate(); err != nil {
		t.Fatal(err)
	}
	if err = h.ActivateProfile(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxReturnHeightAfterEarlyUngrab(t *testing.T) {
	if os.Getenv("KRASIS_X11_TEST") != "1" {
		t.Skip("requires isolated Xvfb")
	}
	for _, localMove := range []bool{false, true} {
		t.Run(fmt.Sprintf("localMove=%t", localMove), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			d, err := x11desktop.Open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			s := startSourceSession(t, 8, &recordingSourceSink{})
			h := &SourceHook{desktop: d, session: s, root: ctx}
			if err := d.SetPosition(ctx, 20, 25); err != nil {
				t.Fatal(err)
			}
			if err := h.ActivateProfile(ctx); err != nil {
				t.Fatal(err)
			}
			// Combined deactivation stops the source first. Schedule one poll
			// before the authenticated return reaches the native capture owner.
			s.Deactivate()
			if err := h.tickLocked(ctx, s, nil); err != nil {
				t.Fatal(err)
			}
			wantX, wantY := int32(20), d.Dimensions().Height-1
			if localMove {
				wantX, wantY = 21, 50
				if err := d.SetPosition(ctx, wantX, wantY); err != nil {
					t.Fatal(err)
				}
			}
			h.DeactivateProfile(control.WithEdgeHeight(ctx, 65536))
			// A second cleanup must not apply another placement.
			h.DeactivateProfile(control.WithEdgeHeight(ctx, 1))
			x, y, err := d.Position(ctx)
			if err != nil || x != wantX || y != wantY {
				t.Fatalf("cursor=(%d,%d), want (%d,%d), err=%v", x, y, wantX, wantY, err)
			}
		})
	}
}

func TestLinuxInboundCursorMotionDoesNotStartOutboundHandoff(t *testing.T) {
	if os.Getenv("KRASIS_X11_TEST") != "1" {
		t.Skip("requires isolated Xvfb")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d, err := x11desktop.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	g := d.Dimensions()
	input, closeInput, err := OpenLinuxInput(ctx, 32, g.Width)
	if err != nil {
		t.Fatal(err)
	}
	defer closeInput()
	injection := input.injection.(*linuxInjection)
	s, err := NewSourceSession(8, &recordingSourceSink{})
	if err != nil {
		t.Fatal(err)
	}
	detector, err := control.NewBoundaryDetector(control.BoundaryConfig{
		Edge: control.ScreenEdgeLeft, ScreenWidth: g.Width, RearmDistance: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	emitter, err := control.NewBoundaryIntentEmitter(detector)
	if err != nil {
		t.Fatal(err)
	}
	cx, cy := d.Center()
	if err := d.SetPosition(ctx, cx, cy); err != nil {
		t.Fatal(err)
	}
	hook := &SourceHook{desktop: d, session: s, root: ctx, lastX: cx, lastY: cy}
	hook.SetX11InputOrigin(input)
	tick := func() {
		t.Helper()
		if err := hook.tickLocked(ctx, s, emitter); err != nil {
			t.Fatal(err)
		}
	}
	noIntent := func() {
		t.Helper()
		select {
		case intent := <-emitter.Intents():
			t.Fatalf("injected cursor motion created an outbound intent: %+v", intent)
		default:
		}
	}

	if err := input.Move(ctx, -cx, 0); err != nil {
		t.Fatal(err)
	}
	tick()
	noIntent()
	if hook.lastX != 0 {
		t.Fatalf("remote move did not reach the native left edge: %d", hook.lastX)
	}

	if err := injection.SetCursorPosition(ctx, cx, cy); err != nil {
		t.Fatal(err)
	}
	tick()
	if err := injection.SetCursorPosition(ctx, 0, cy); err != nil {
		t.Fatal(err)
	}
	tick()
	noIntent()

	// The test client stands in for a physical move after the native
	// injection, but before the source hook has polled again. Both samples
	// of the net position are identical, so only the injected baseline can
	// distinguish this real outward movement from no movement.
	if err := injection.SetCursorPosition(ctx, cx, cy); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Move(ctx, -cx, 0); err != nil {
		t.Fatal(err)
	}
	tick()
	select {
	case intent := <-emitter.Intents():
		if intent.Edge != control.ScreenEdgeLeft {
			t.Fatalf("local motion produced the wrong edge: %+v", intent)
		}
	default:
		t.Fatal("local edge motion after injection was lost")
	}
}
