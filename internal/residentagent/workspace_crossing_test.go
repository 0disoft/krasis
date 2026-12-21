//go:build linux || windows

package residentagent

import (
	"bytes"
	"context"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

type crossingPort struct {
	*pairPort
	moves atomic.Int32
}

func (p *crossingPort) Move(context.Context, int32, int32) error {
	p.moves.Add(1)
	return nil
}

type crossingSample struct{ boundary, commit time.Duration }

// Loopback uses one monotonic clock. Do not substitute timestamps from two
// PCs or interpret successful delivery as an application acknowledgement.
func crossingRound(t *testing.T, ctx context.Context, src, dst []pairNode, mode string, condition string) [2]crossingSample {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	active, err := pairState(t, src[0]).Selection.Current()
	if err != nil {
		t.Fatal(err)
	}
	a := active.Local
	db, dc := src[0].run.Review.RemoteDisplay, src[1].run.Review.RemoteDisplay
	b, c := active.Displays[db].Device, active.Displays[dc].Device
	bc, cb := v1.SeedID("route", db+dc), v1.SeedID("route", dc+db)
	var ab string
	for id, r := range active.Spaces[active.Active].Routes {
		if active.Displays[r.From.Display].Device == a && r.To.Display == db {
			ab = id
		}
	}
	if ab == "" {
		t.Fatal("missing initial route")
	}
	events := make(chan HandoffEvent, 4)
	ready := make(chan string, 2)
	marks := make(chan HandoffMark, 10)
	done := make(chan error, 1)
	var ports [2]*crossingPort
	var finished [2]chan error
	var entered, calls [2]atomic.Int32
	for i := range 2 {
		ports[i] = &crossingPort{pairPort: &pairPort{make(chan uint32, 1), make(chan uint32, 1)}}
		finished[i] = make(chan error, 2)
	}
	run := func(local, id string) *HandoffRun {
		view, e := active.InputView(local)
		if e != nil {
			t.Fatal(e)
		}
		digest, e := view.HandoffDigest()
		if e != nil {
			t.Fatal(e)
		}
		return &HandoffRun{Source: a, Plan: view, Approved: digest, Route: id, Height: 32768, Check: ctx.Err, Timing: marks, prepareCodec: codecExperiment(mode == "codec")}
	}
	receivers := map[string]*HandoffRun{ab: run(b, ab), bc: run(c, bc), cb: run(b, cb)}
	open := func(i int, route string) net.Conn {
		calls[i].Add(1)
		l, r := net.Pipe()
		n := dst[i]
		n.run.Port = ports[i]
		rx := *receivers[route]
		n.run.Handoff = &rx
		n.run.Handoff.Enter = func(_ context.Context, port v1.Port, _ control.EdgeHeight) error {
			if port != active.Spaces[active.Active].Routes[route].To {
				return v1.ErrDenied
			}
			entered[i].Add(1)
			return nil
		}
		go func() { finished[i] <- n.operations.RunWorkspacePair(ctx, r, n.run) }()
		return l
	}
	tx := src[0]
	h := run(a, ab)
	h.Events, h.Prepared, h.PrepareCandidates = events, ready, mode != "cold"
	h.Dial = func(_ context.Context, id string) (net.Conn, v1.PairReview, error) {
		if id == c {
			return open(1, bc), src[1].run.Review, nil
		}
		if id == b {
			return open(0, cb), src[0].run.Review, nil
		}
		return nil, v1.PairReview{}, v1.ErrDenied
	}
	tx.run.Sending, tx.run.Handoff = true, h
	go func() { done <- tx.operations.RunWorkspacePair(ctx, open(0, ab), tx.run) }()
	next := func(phase HandoffPhase) time.Time {
		select {
		case m := <-marks:
			if m.Phase != phase || m.At.IsZero() {
				t.Fatal("unexpected timing mark", phase, m.Phase)
			}
			return m.At
		case e := <-done:
			t.Fatal(mode, condition, "early exit waiting for", phase, e)
		case <-ctx.Done():
			t.Fatal(mode, condition, "waiting for", phase, ctx.Err())
		}
		return time.Time{}
	}
	move := HandoffEvent{Action: control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}}
	events <- move
	next(LeaseCommitted)
	next(InputDelivered)
	var samples [2]crossingSample
	var startTransfer func()
	if condition == "transfer" {
		start, finish := crossingTransfer(t, ctx, src[0], dst[0])
		startTransfer = start
		defer finish()
	}
	for i, route := range []string{bc, cb} {
		events <- HandoffEvent{Candidates: []string{route}}
		if h.PrepareCandidates {
			select {
			case id := <-ready:
				if id != route {
					t.Fatal("wrong hint")
				}
			case e := <-done:
				t.Fatal(e)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		if entered[1-i].Load() != int32(i) || ports[1-i].moves.Load() != int32(i) {
			t.Fatal("input before selection")
		}
		if condition == "suspend" {
			// Model a supervisor draining the old lease and cancelling hints
			// before sleep. Resume must open a new reviewed session.
			close(events)
			if e := <-done; e != nil {
				t.Fatal(e)
			}
			if e := <-finished[0]; e != nil {
				t.Fatal(e)
			}
			if h.PrepareCandidates && <-finished[1] == nil {
				t.Fatal("candidate survived drain")
			}
			if entered[1].Load() != 0 || ports[1].moves.Load() != 0 || pairState(t, src[0]).Outstanding {
				t.Fatal("unsafe suspend")
			}
			return samples
		}
		if startTransfer != nil && i == 0 {
			startTransfer()
		}
		crossing := HandoffEvent{Route: route, Height: 32768, ObservedAt: time.Now()}
		if condition == "transfer" || condition == "resume" {
			from := active.Spaces[active.Active].Routes[route].From
			detector, e := control.NewBoundaryDetector(control.BoundaryConfig{Edge: from.Edge, ScreenWidth: 1920, ScreenHeight: 1080, RearmDistance: 64, EdgeSpan: from.Span})
			if e != nil {
				t.Fatal(e)
			}
			emitter, e := control.NewBoundaryIntentEmitter(detector)
			if e != nil {
				t.Fatal(e)
			}
			if e = emitter.ObserveHeight(control.InputAction{Kind: control.InputPointerMove, DeltaY: []int32{1, -1}[i]}, []int32{1079, 0}[i], 32768); e != nil {
				t.Fatal(e)
			}
			select {
			case intent := <-emitter.Intents():
				crossing, e = BoundaryHandoff(active, from.Display, intent)
				if e != nil || crossing.Route != route || crossing.ObservedAt != intent.DecidedAt {
					t.Fatal("wrong boundary", e)
				}
			default:
				t.Fatal("no emitted crossing")
			}
		}
		start := crossing.ObservedAt
		events <- crossing
		events <- move
		if next(BoundaryObserved) != start {
			t.Fatal("boundary timestamp replaced")
		}
		commit, end := next(LeaseCommitted), next(InputDelivered)
		if !commit.After(start) || !end.After(commit) {
			t.Fatal("incomplete timing")
		}
		samples[i] = crossingSample{end.Sub(start), end.Sub(commit)}
		if e := <-finished[i]; e != nil {
			t.Fatal(e)
		}
	}
	close(events)
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if e := <-finished[0]; e != nil {
		t.Fatal(e)
	}
	for i, n := range []int32{2, 1} {
		if entered[i].Load() != n || ports[i].moves.Load() != n || calls[i].Load() != n {
			t.Fatal("mismatched input, entry or dial count", i)
		}
	}
	if len(marks) != 0 || pairState(t, src[0]).Outstanding {
		t.Fatal("extra measurement or outstanding input")
	}
	return samples
}

// Keep an independent job open across the measured round. Its final
// publication must still pass byte verification after both transitions.
func crossingTransfer(t *testing.T, ctx context.Context, src, dst pairNode) (start, finish func()) {
	t.Helper()
	data := make([]byte, 16<<20)
	readyFile, complete := make(chan struct{}), make(chan struct{})
	proceed := make(chan struct{})
	send, receive, path := jobFile(t, src, dst, data, func(pos int64) {
		switch pos {
		case 1 << 20:
			close(readyFile)
			select {
			case <-proceed:
			case <-ctx.Done():
			}
		case 15 << 20:
			select {
			case <-complete:
			case <-ctx.Done():
			}
		}
	})
	file := startJobPair(ctx, send, receive)
	select {
	case <-readyFile:
	case e := <-file:
		t.Fatal("file start", e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	return func() { close(proceed) }, func() {
		close(complete)
		if t.Failed() {
			return
		}
		for range 2 {
			select {
			case e := <-file:
				if e != nil {
					t.Fatal("file", e)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		got, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(got, data) {
			t.Fatal("transfer integrity", e)
		}
	}
}

func TestSelectedCrossingEquivalence(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	src, dst, _ := votedRoster(t, ctx, true)
	for _, mode := range []string{"cold", "tls", "codec"} {
		t.Run(mode, func(t *testing.T) { crossingRound(t, ctx, src, dst, mode, "idle") })
	}
}

func TestSelectedCrossingConditions(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	for _, mode := range []string{"cold", "tls", "codec"} {
		for _, load := range []string{"transfer", "resume"} {
			t.Run(mode+"/"+load, func(t *testing.T) {
				// One independent transfer journal per mode. Reusing a
				// published file ID would exercise replay protection.
				src, dst, _ := votedRoster(t, ctx, true)
				if load == "resume" {
					crossingRound(t, ctx, src, dst, mode, "suspend")
				}
				samples := crossingRound(t, ctx, src, dst, mode, load)
				for i, s := range samples {
					t.Logf("loopback %s %s %s boundary=%v commit=%v", mode, load, []string{"B-C", "C-B"}[i], s.boundary, s.commit)
				}
			})
		}
	}
}

func TestTimingDoesNotBlockOrInventBoundary(t *testing.T) {
	marks := make(chan HandoffMark, 1)
	h := HandoffRun{Timing: marks}
	h.mark(BoundaryObserved, time.Time{})
	if len(marks) != 0 {
		t.Fatal("manual switch counted as physical crossing")
	}
	h.mark(LeaseCommitted, time.Time{})
	done := make(chan struct{})
	go func() { h.mark(InputDelivered, time.Time{}); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("slow observer blocked input")
	}
	if m := <-marks; m.Phase != LeaseCommitted || m.At.IsZero() {
		t.Fatal("unexpected mark")
	}
}
