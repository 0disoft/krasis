package wininput

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
)

type clickScreen struct {
	linuxTestPort
	width, height int32
	clicks        int
	pressErr      error
}

func (s *clickScreen) displayGeometry(context.Context) (DisplayGeometry, error) {
	return DisplayGeometry{Count: 1, Width: s.width, Height: s.height}, nil
}
func (s *clickScreen) Press(context.Context, control.PressedToken) error {
	s.clicks++
	return s.pressErr
}

func TestFirstClickPlacement(t *testing.T) {
	ctx := t.Context()
	button := control.PressedToken{Kind: control.PressedMouseButton, Code: 1}
	for _, width := range []int32{1280, 1536, 1920, 2560, 3840} {
		for _, edge := range []control.ScreenEdge{control.ScreenEdgeRight, control.ScreenEdgeLeft} {
			for _, delta := range [][2]int32{{0, 0}, {1, 0}, {125, 37}, {700, -250}, {4500, 3000}} {
				screen := &clickScreen{width: width, height: width * 9 / 16}
				a, err := NewInputAdapterWithInjection(10, width, screen)
				if err != nil {
					t.Fatal(err)
				}
				stop, e := a.BeginEntryConfirmation()
				if e != nil {
					t.Fatal(e)
				}
				if err = a.PrepareEntry(ctx, edge); err != nil {
					t.Fatal(err)
				}
				a.CommitEntry()
				dx, dy := delta[0], delta[1]
				if edge == control.ScreenEdgeLeft {
					dx = -dx
				}
				wantX := max(int32(0), min(width-1, screen.x+dx))
				wantY := max(int32(0), min(screen.height-1, screen.y+dy))
				if dx != 0 || dy != 0 {
					screen.x = width / 2 // an unrelated warp must not redefine the entry origin
					if err = a.Move(ctx, dx, dy); err != nil {
						t.Fatal(err)
					}
				}
				if err = a.VerifyEntryPosition(ctx); err != nil {
					t.Fatal(err)
				}
				if err = a.Press(ctx, button); err != nil || screen.clicks != 1 || screen.x != wantX || screen.y != wantY {
					t.Fatal(width, edge, delta, err)
				}
				if err = a.Release(ctx, button); err != nil {
					t.Fatal(err)
				}
				stop()
			}
		}
	}
}
func TestFirstClickFailsClosed(t *testing.T) {
	for _, scenario := range []string{"unconfirmed", "before", "after", "failed-write"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			p := &clickScreen{width: 1920, height: 1080}
			a, e := NewInputAdapterWithInjection(10, p.width, p)
			if e != nil {
				t.Fatal(e)
			}
			stop, e := a.BeginEntryConfirmation()
			if e != nil {
				t.Fatal(e)
			}
			defer stop()
			if e = a.PrepareEntry(ctx, control.ScreenEdgeRight); e != nil {
				t.Fatal(e)
			}
			a.CommitEntry()
			switch scenario {
			case "before":
				p.x++
				if a.VerifyEntryPosition(ctx) == nil {
					t.Fatal("accepted drift")
				}
			case "after":
				if e = a.VerifyEntryPosition(ctx); e != nil {
					t.Fatal(e)
				}
				p.y++
			case "failed-write":
				p.fail = errors.New("unknown")
				if a.Move(ctx, 10, 10) == nil || p.writes != 2 {
					t.Fatal("retry or false success")
				}
			}
			if a.Press(ctx, control.PressedToken{Kind: control.PressedMouseButton, Code: 1}) == nil || p.clicks != 0 {
				t.Fatal("unexpected click")
			}
		})
	}
}

func TestLatestPositionRollback(t *testing.T) {
	ctx := t.Context()
	screen := &clickScreen{width: 100, height: 80}
	rect := control.MonitorRect{Width: 100, Height: 80}
	a, e := NewInputAdapterWithInjection(10, 100, screen)
	if e != nil {
		t.Fatal(e)
	}
	var cp EntryCheckpoint
	stop, e := a.BeginEntryConfirmation()
	if e != nil {
		t.Fatal(e)
	}
	a.UseEntryCheckpoint(&cp, nil)
	if e = a.PrepareEntry(ctx, control.ScreenEdgeRight); e != nil {
		t.Fatal(e)
	}
	a.CommitEntry()
	var path control.PointerPath
	for i, dx := range []int32{120, -20} {
		if !path.Append(rect, control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: uint64(i + 1)}, control.InputAction{Kind: control.InputPointerMove, DeltaX: dx}) {
			t.Fatal("path")
		}
	}
	if e = a.MovePath(ctx, path); e != nil || screen.x != 79 || screen.writes != 2 {
		t.Fatal(e, screen.x, screen.writes)
	}
	screen.fail = errors.New("unknown")
	if e = a.MovePath(ctx, path); e == nil || screen.writes != 3 {
		t.Fatal("replay")
	}
	stop()
	screen.fail = nil
	stop, e = a.BeginEntryConfirmation()
	if e != nil {
		t.Fatal(e)
	}
	defer stop()
	a.UseEntryCheckpoint(nil, &cp)
	if e = a.PrepareEntry(ctx, control.ScreenEdgeRight); e != nil || screen.x != 79 {
		t.Fatal("lost verified checkpoint", e)
	}
	a.CommitEntry()
	if e = a.PrepareEntry(ctx, control.ScreenEdgeRight); e != nil || screen.x != 1 {
		t.Fatal("reused checkpoint", e)
	}
}

func TestFirstClickX11Readback(t *testing.T) { testX11Readback(t, false) }
func TestClickX11Readback(t *testing.T)      { testX11Readback(t, true) }
func testX11Readback(t *testing.T, every bool) {
	if os.Getenv("KRASIS_X11_TEST") != "1" {
		t.Skip("requires isolated Xvfb")
	}
	ctx := t.Context()
	g := CurrentDisplayGeometry()
	if !g.Valid() {
		t.Fatal(g)
	}
	a, closeInput, err := OpenLinuxInput(ctx, 10, g.Width)
	if err != nil {
		t.Fatal(err)
	}
	defer closeInput()
	stop, err := a.BeginEntryConfirmation()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := a.PrepareEntry(ctx, control.ScreenEdgeRight); err != nil {
		t.Fatal(err)
	}
	a.CommitEntry()
	if err := a.Move(ctx, 35, 5); err != nil {
		t.Fatal(err)
	}
	verify := a.VerifyEntryPosition
	count := 1
	if every {
		verify = a.VerifyClickPosition
		count = 3
	}
	for range count {
		if err := verify(ctx); err != nil {
			t.Fatal(err)
		}
		button := control.PressedToken{Kind: control.PressedMouseButton, Code: 1}
		if err := a.Press(ctx, button); err != nil {
			t.Fatal(err)
		}
		if err := a.Release(ctx, button); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClickAfterDragRequiresFreshReadback(t *testing.T) {
	for _, drift := range []string{"before", "after", "unknown", "none"} {
		t.Run(drift, func(t *testing.T) {
			ctx := t.Context()
			p := &clickScreen{width: 100, height: 80}
			a, err := NewInputAdapterWithInjection(10, p.width, p)
			if err != nil {
				t.Fatal(err)
			}
			stop, err := a.BeginEntryConfirmation()
			if err != nil {
				t.Fatal(err)
			}
			defer stop()
			if err = a.PrepareEntry(ctx, control.ScreenEdgeRight); err != nil {
				t.Fatal(err)
			}
			a.CommitEntry()
			button := control.PressedToken{Kind: control.PressedMouseButton, Code: 1}
			if err = a.VerifyClickPosition(ctx); err != nil {
				t.Fatal(err)
			}
			if err = a.Press(ctx, button); err != nil {
				t.Fatal(err)
			}
			if err = a.Move(ctx, 7, 2); err != nil {
				t.Fatal(err)
			}
			if err = a.Release(ctx, button); err != nil {
				t.Fatal(err)
			}
			if a.Press(ctx, button) == nil || p.clicks != 1 {
				t.Fatal("reused first confirmation")
			}
			if drift == "before" {
				p.x++
			}
			err = a.VerifyClickPosition(ctx)
			if drift == "before" {
				if err == nil || p.clicks != 1 {
					t.Fatal("accepted drift before verification")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if drift == "after" {
				p.x++
			}
			if drift == "unknown" {
				p.pressErr = &application.InjectionError{Certainty: application.InjectionOutcomeUnknown, Requested: 1, Cause: errors.New("lost result")}
				if err = a.Press(ctx, button); err != p.pressErr || p.clicks != 2 {
					t.Fatal(err, p.clicks)
				}
				p.pressErr = nil
				if a.Press(ctx, button) == nil || p.clicks != 2 {
					t.Fatal("retried uncertain press")
				}
				return
			}
			err = a.Press(ctx, button)
			if drift == "after" {
				if err == nil || p.clicks != 1 {
					t.Fatal("accepted drift after verification")
				}
			} else if err != nil || p.clicks != 2 {
				t.Fatal(err, p.clicks)
			}
			if a.Press(ctx, button) == nil {
				t.Fatal("reused confirmation")
			}
		})
	}
}

func TestMotionAnchorUsesActualCursor(t *testing.T) {
	screen := &clickScreen{width: 1000, height: 800}
	a, err := NewInputAdapterWithInjection(10, 1000, screen)
	if err != nil {
		t.Fatal(err)
	}
	stop, err := a.BeginEntryConfirmation()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	ctx := t.Context()
	if err = a.PrepareEntry(ctx, control.ScreenEdgeRight); err != nil {
		t.Fatal(err)
	}
	a.CommitEntry()
	var path control.PointerPath
	if !path.Append(a.first.rect, control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: 1}, control.InputAction{Kind: control.InputPointerMove, DeltaX: 5}) {
		t.Fatal("path")
	}
	if err = a.MovePath(ctx, path); err != nil {
		t.Fatal(err)
	}
	screen.x, screen.y = 300, 250
	if x, y, e := a.ReadMotionAnchor(ctx); e != nil || x != 300 || y != 250 {
		t.Fatal(x, y, e)
	}
	if err = a.MovePath(ctx, path); err != nil || screen.x != 305 || screen.y != 250 {
		t.Fatal(screen.x, screen.y, err)
	}
	screen.x = 1000
	if _, _, e := a.ReadMotionAnchor(ctx); e == nil {
		t.Fatal("outside display")
	}
}
