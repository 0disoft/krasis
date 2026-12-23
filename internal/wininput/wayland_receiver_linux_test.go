//go:build linux

package wininput

import (
	"bufio"
	"context"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

func TestWaylandReceiverStagesEntryUntilCommitAndReturnsAtPhysicalEdge(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reader, writer := io.Pipe()
	defer writer.Close()
	commands := make(chan string, 10)
	r := &WaylandReceiver{root: ctx, stop: cancel, done: make(chan struct{}), input: writer, messages: make(chan pointerMessage), geometry: DisplayGeometry{Count: 1, Width: 1920, Height: 1080}}
	go func() {
		defer close(r.done)
		defer reader.Close()
		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			commands <- scanner.Text()
			select {
			case r.messages <- pointerMessage{kind: "ok"}:
			case <-ctx.Done():
				return
			}
		}
	}()
	var err error
	r.InputAdapter, err = NewInputAdapterWithInjection(32, 1920, (*waylandDevice)(r))
	if err != nil {
		t.Fatal(err)
	}
	intent := control.ReturnIntent{SessionID: "test", Epoch: "one"}
	arm := func() {
		t.Helper()
		if err := r.ArmReturn(intent, control.ScreenEdgeLeft); err != nil {
			t.Fatal(err)
		}
		if err := r.PrepareEntry(ctx, control.ScreenEdgeLeft); err != nil {
			t.Fatal(err)
		}
	}
	arm()
	if _, err := r.RollbackEntry(ctx); err != nil {
		t.Fatal(err)
	}
	r.DisarmReturn(intent)
	if len(commands) != 0 {
		t.Fatal("uncommitted lease moved the pointer")
	}
	arm()
	r.CommitEntry()
	if got := <-commands; !strings.HasPrefix(got, "move 1918 ") {
		t.Fatalf("unexpected entry: %s", got)
	}
	if err := r.Move(ctx, -70, 20); err != nil {
		t.Fatal(err)
	}
	if err := r.Move(ctx, 200, 0); err != nil {
		t.Fatal(err)
	}
	select {
	case actual := <-r.ReturnIntents():
		if actual.SessionID != intent.SessionID || actual.Epoch != intent.Epoch || actual.Height == 0 {
			t.Fatalf("wrong return intent: %+v", actual)
		}
	default:
		t.Fatal("cursor did not return at the edge after rearming")
	}
	if err := r.ResetAfterSession(); err != nil {
		t.Fatal(err)
	}
	if err := r.Move(ctx, 1, 0); err == nil {
		t.Fatal("retired lease accepted input")
	}
	arm()
	r.CommitEntry()
	if err := r.Move(ctx, -20, 0); err != nil {
		t.Fatal("new transport could not receive input:", err)
	}
}

func TestWaylandReceiveScanCodesArePhysicalKeys(t *testing.T) {
	for scan, evdev := range map[uint32]uint32{30: 30, 0x1001d: 97, 0x10048: 103, 0x1005b: 125, 0xffff: 0} {
		if actual := waylandReceiveKey(scan); actual != evdev {
			t.Fatalf("scan %x = %d, want %d", scan, actual, evdev)
		}
	}
}

type discardWaylandCommand struct{ io.Writer }

func (discardWaylandCommand) Close() error { return nil }

func BenchmarkWaylandCommand(b *testing.B) {
	r := WaylandReceiver{input: discardWaylandCommand{io.Discard}, messages: make(chan pointerMessage, 1), stop: func() { b.Fatal("stopped") }}
	b.ReportAllocs()
	for b.Loop() {
		r.messages <- pointerMessage{kind: "ok"}
		if err := r.send(b.Context(), "move", 1920, 1080); err != nil {
			b.Fatal(err)
		}
	}
}

func TestWaylandReusedCommandDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stopped := false
		r := WaylandReceiver{input: discardWaylandCommand{io.Discard}, messages: make(chan pointerMessage, 1), stop: func() { stopped = true }}
		for _, line := range []string{"ok 0 0", "ok  0 0"} {
			m, err := parseReceiverMessage([]byte(line))
			if err != nil {
				t.Fatal(err)
			}
			r.messages <- m
			if err := r.send(t.Context(), "move", 1, -1); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
		}
		start := time.Now()
		if err := r.send(t.Context(), "move", 2, -2); err != ErrInputInjection || !stopped || time.Since(start) != 500*time.Millisecond {
			t.Fatal(err, stopped, time.Since(start))
		}
	})
}
