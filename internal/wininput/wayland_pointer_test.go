package wininput

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/cleanupresult"
	"github.com/0disoft/krasis/internal/control"
)

type pointerCommands struct{ bytes.Buffer }

func (*pointerCommands) Close() error { return nil }

func TestWaylandMouseLeaseAndReturn(t *testing.T) {
	for _, edge := range []control.ScreenEdge{control.ScreenEdgeLeft, control.ScreenEdgeRight, control.ScreenEdgeTop, control.ScreenEdgeBottom} {
		t.Run(string(edge), func(t *testing.T) {
			commands := &pointerCommands{}
			p := &WaylandPointer{input: commands, edge: edge, size: DisplayGeometry{Count: 1, Width: 1920, Height: 1080}, rearm: 32}
			detector, err := control.NewBoundaryDetector(control.BoundaryConfig{Edge: edge, ScreenWidth: 1920, ScreenHeight: 1080, RearmDistance: 32})
			if err != nil {
				t.Fatal(err)
			}
			b, err := control.NewBoundaryIntentEmitter(detector)
			if err != nil {
				t.Fatal(err)
			}
			sink := &recordingSourceSink{sent: make(chan control.InputAction, 8)}
			s := startSourceSession(t, 8, sink)
			send := func(line string) {
				t.Helper()
				m, err := parsePointerMessage(line)
				if err != nil {
					t.Fatal(err)
				}
				if err = p.observe(s, b, m); err != nil {
					t.Fatal(err)
				}
			}
			if !errors.Is(p.Activate(), ErrSourceSession) {
				t.Fatal("accepted without barrier")
			}
			_, span := edge.Axis(p.size.Width, p.size.Height)
			send("edge 8 400")
			select {
			case intent := <-b.Intents():
				if intent.Edge != edge || intent.Height != control.NormalizeEdgeHeight(400, 0, span) {
					t.Fatal(intent)
				}
			default:
				t.Fatal("missing boundary intent")
			}
			send("key 47 1")
			send("move 9 -4") // before the grant
			if err := p.Activate(); err != nil {
				t.Fatal(err)
			}
			send("key 97 1")
			send("key 97 0")
			send("move 10 -3")
			send("button 1 1")
			send("button 1 1")
			send("button 1 0")
			send("wheel 0 -120")
			for _, want := range []control.InputAction{{Kind: control.InputKeyDown, Code: 0x1001d}, {Kind: control.InputKeyUp, Code: 0x1001d}, {Kind: control.InputPointerMove, DeltaX: 10, DeltaY: -3}, {Kind: control.InputButtonDown, Code: 1}, {Kind: control.InputButtonUp, Code: 1}, {Kind: control.InputWheel, DeltaY: -120}} {
				if got := receiveAction(t, sink.sent); got != want {
					t.Fatalf("got %+v, want %+v", got, want)
				}
			}
			p.DeactivateProfile(control.WithEdgeHeight(context.Background(), 65536))
			send("move 7 4")
			if commands.String() != fmt.Sprintf("grant 8\nrelease 8 %d\n", span-1) || p.Active() {
				t.Fatal(commands.String())
			}
			send("edge 9 100")
			select {
			case <-b.Intents():
			default:
				t.Fatal("second crossing failed")
			}
			m := pointerMessage{kind: "edge", x: 10, y: 12}
			if !errors.Is(p.observe(s, b, m), ErrSourceSession) {
				t.Fatal("accepted overlapping activation")
			}
		})
	}
}

func TestWaylandCaptureRearmsAfterTransportAttemptWithoutClosingPortal(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	reader, writer := io.Pipe()
	defer writer.Close()
	p := &WaylandPointer{input: writer, done: make(chan struct{}), events: make(chan pointerMessage), stop: stop}
	commands := make(chan string, 8)
	go func() {
		defer close(p.done)
		defer reader.Close()
		send := func(m pointerMessage) {
			select {
			case p.events <- m:
			case <-ctx.Done():
			}
		}
		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			command := scanner.Text()
			commands <- command
			switch command {
			case "enable":
				send(pointerMessage{kind: "enabled"})
			case "pause":
				// The previous transport may still have a queued activation.
				send(pointerMessage{kind: "edge", x: 3, y: 44})
				send(pointerMessage{kind: "paused"})
			}
		}
	}()
	for range 2 {
		transport, cancel := context.WithCancel(ctx)
		result := make(chan error, 1)
		go func() {
			result <- p.RunWithBoundary(transport, nil, nil, cancel)
		}()
		select {
		case err := <-result:
			if err != context.Canceled {
				t.Fatalf("transport retirement returned %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("transport retirement did not finish")
		}
		cancel()
		if got := <-commands; got != "enable" {
			t.Fatalf("unexpected startup command %q", got)
		}
		if p.phase.Load() != capturePaused || !p.firstPush.IsZero() {
			t.Fatal("capture was not ready for reuse")
		}
		if got := <-commands; got != "pause" {
			t.Fatalf("unexpected retirement command %q", got)
		}
		if ctx.Err() != nil {
			t.Fatal("transport retirement closed the portal owner")
		}
	}
}

func TestWaylandVerticalCornerActivationReleasesWithoutAnInputLease(t *testing.T) {
	commands := &pointerCommands{}
	p := &WaylandPointer{input: commands, edge: control.ScreenEdgeBottom, size: DisplayGeometry{Width: 1920, Height: 1080}, rearm: 32}
	if err := p.observe(nil, nil, pointerMessage{kind: "edge", x: 10, y: 1}); err != nil {
		t.Fatal(err)
	}
	if commands.String() != "release 10 1\n" || p.id != 0 || p.Active() {
		t.Fatal("corner retained the compositor capture", commands.String(), p.id)
	}
}

type alternatePointerObserver struct {
	height control.EdgeHeight
}

func (*alternatePointerObserver) Observe(control.InputAction, int32) error    { return nil }
func (o *alternatePointerObserver) ObserveAlternateEdge(h control.EdgeHeight) { o.height = h }

func TestWaylandAlternateEdgeDoesNotAcquireOrExportInput(t *testing.T) {
	cmd := &pointerCommands{}
	p := &WaylandPointer{input: cmd, edge: control.ScreenEdgeLeft, size: DisplayGeometry{Width: 1600, Height: 900},
		alternate: WaylandAlternate{Edge: control.ScreenEdgeTop, Rearm: 32, Band: control.EdgeSpan{Start: 25, End: 75}}}
	observer := &alternatePointerObserver{}
	for _, line := range []pointerMessage{{kind: "alternate", x: 2, y: 150}, {kind: "move", x: 0, y: -10}} {
		if err := p.observe(nil, observer, line); err != nil {
			t.Fatal(err)
		}
	}
	if observer.height != 0 {
		t.Fatal("outside partial segment")
	}
	if err := p.observe(nil, observer, pointerMessage{kind: "alternate", x: 2, y: 800}); err != nil {
		t.Fatal(err)
	}
	if observer.height != control.NormalizeEdgeHeight(800, 0, 1600) || cmd.Len() != 0 || p.Active() ||
		!errors.Is(p.Activate(), ErrSourceSession) {
		t.Fatal("advisory barrier acquired a lease", observer.height, cmd.String())
	}
	p.id = 7
	if err := p.observe(nil, observer, pointerMessage{kind: "alternate", x: 2, y: 805}); !errors.Is(err, ErrSourceSession) {
		t.Fatal("even a stale helper event must not change an active lease", err)
	}
}

func TestWaylandDoublePushReleasesFirstActivation(t *testing.T) {
	commands := &pointerCommands{}
	p := &WaylandPointer{input: commands, edge: control.ScreenEdgeRight, size: DisplayGeometry{Count: 1, Width: 1920, Height: 1080}, rearm: 32}
	p.RequireDoublePush()
	d, err := control.NewBoundaryDetector(control.BoundaryConfig{Edge: p.edge, ScreenWidth: 1920, ScreenHeight: 1080, RearmDistance: 32})
	if err != nil {
		t.Fatal(err)
	}
	b, err := control.NewBoundaryIntentEmitter(d)
	if err != nil {
		t.Fatal(err)
	}
	push := func(id int64) {
		if err := p.observe(nil, b, pointerMessage{"edge", id, 400}); err != nil {
			t.Fatal(err)
		}
	}
	push(1)
	if commands.String() != "release 1 400\n" || p.id != 0 || len(b.Intents()) != 0 {
		t.Fatal(commands.String(), p.id)
	}
	p.firstPush = time.Now().Add(-time.Second)
	push(2)
	if p.id != 0 || len(b.Intents()) != 0 {
		t.Fatal("expired activation")
	}
	push(3)
	if p.id != 3 || len(b.Intents()) != 1 {
		t.Fatal("no second activation")
	}
}

func TestWaylandCaptureRejectsDuplicateAndRetiredOwners(t *testing.T) {
	stops := 0
	p := &WaylandPointer{stop: func() { stops++ }}
	if !p.claim(captureArming) {
		t.Fatal("initial claim")
	}
	for _, phase := range []uint32{captureArming, captureArmed, capturePausing, captureParked} {
		p.phase.Store(phase)
		if err := p.RunWithBoundary(t.Context(), nil, nil, nil); err != ErrSourceSession || p.phase.Load() != phase {
			t.Fatal(phase, err)
		}
	}
	p.retire()
	p.retire()
	if stops != 1 || p.claim(captureArming) {
		t.Fatal(stops)
	}
}

func TestWaylandPendingGrantTimeoutRequiresPauseReceipt(t *testing.T) {
	for _, mode := range []string{"timeout", "lost-pause", "granted", "held"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				commands := &pointerCommands{}
				p := &WaylandPointer{input: commands, done: make(chan struct{}), events: make(chan pointerMessage, 4), stop: cancel, edge: control.ScreenEdgeRight, size: DisplayGeometry{Count: 1, Width: 1920, Height: 1080}, rearm: 32}
				detector, err := control.NewBoundaryDetector(control.BoundaryConfig{Edge: p.edge, ScreenWidth: 1920, ScreenHeight: 1080, RearmDistance: 32})
				if err != nil {
					t.Fatal(err)
				}
				b, err := control.NewBoundaryIntentEmitter(detector)
				if err != nil {
					t.Fatal(err)
				}
				p.events <- pointerMessage{kind: "enabled"}
				p.events <- pointerMessage{kind: "edge", x: 8, y: 400}
				result := make(chan error, 1)
				go func() { result <- p.RunWithBoundary(ctx, nil, b, nil) }()
				<-b.Intents()
				synctest.Wait()
				if mode == "granted" {
					if err := p.Activate(); err != nil {
						t.Fatal(err)
					}
				}
				time.Sleep(waylandGrantWait + time.Millisecond)
				synctest.Wait()
				if mode == "granted" {
					if !p.Active() || commands.String() != "enable\ngrant 8\n" {
						t.Fatal(commands.String())
					}
					cancel()
					synctest.Wait()
				} else if p.Activate() == nil || commands.String() != "enable\npause\n" {
					t.Fatal("late grant accepted or missing pause", commands.String())
				}
				if mode == "held" {
					p.events <- pointerMessage{kind: "held"}
				}
				if mode != "lost-pause" {
					p.events <- pointerMessage{kind: "paused"}
				}
				err = <-result
				if mode == "granted" {
					if err != context.Canceled {
						t.Fatal(err)
					}
					return
				}
				if mode == "held" {
					if err == nil || !cleanupresult.Confirmed(err) || errors.Is(err, ErrWaylandGrantTimeout) || errors.Is(err, ErrCaptureUnresponsive) {
						t.Fatal("held input must prevent in-place recovery", err)
					}
					return
				}
				if !errors.Is(err, ErrWaylandGrantTimeout) || cleanupresult.Confirmed(err) != (mode == "timeout") {
					t.Fatal(err)
				}
				if mode == "timeout" && (p.phase.Load() != capturePaused || ctx.Err() != nil) {
					t.Fatal("approved capture lost")
				}
			})
		})
	}
}

func TestWaylandLoopHealthRequiresIdlePauseReceipt(t *testing.T) {
	for _, mode := range []string{"clean", "held", "lost", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				commands := &pointerCommands{}
				p := &WaylandPointer{input: commands, done: make(chan struct{}), events: make(chan pointerMessage, 4), stop: cancel}
				snapshot := func() string {
					p.mu.Lock()
					defer p.mu.Unlock()
					return commands.String()
				}
				p.events <- pointerMessage{kind: "enabled"}
				result := make(chan error, 1)
				go func() { result <- p.RunWithBoundary(ctx, nil, nil, nil) }()
				for range 6 {
					if mode != "legacy" {
						p.events <- pointerMessage{kind: "alive"}
					}
					time.Sleep(500 * time.Millisecond)
				}
				synctest.Wait()
				if snapshot() != "enable\n" {
					t.Fatal(snapshot())
				}
				if mode == "legacy" {
					cancel()
				} else {
					time.Sleep(2 * time.Second)
				}
				synctest.Wait()
				if snapshot() != "enable\npause\n" {
					t.Fatal(snapshot())
				}
				if mode == "held" {
					p.events <- pointerMessage{kind: "held"}
				}
				if mode != "lost" {
					p.events <- pointerMessage{kind: "paused"}
				}
				err := <-result
				if mode == "legacy" {
					if err != context.Canceled {
						t.Fatal(err)
					}
					return
				}
				if errors.Is(err, ErrCaptureUnresponsive) != (mode != "held") || cleanupresult.Confirmed(err) != (mode != "lost") {
					t.Fatal(err)
				}
			})
		})
	}
}
