//go:build (linux || windows) && krasis_latency

package residentagent

import (
	"context"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

type timedPressPort struct {
	*pairPort
	at time.Time
}

func (p *timedPressPort) Press(ctx context.Context, k control.PressedToken) error {
	p.at = time.Now()
	return p.pairPort.Press(ctx, k)
}

// Profile the selected channel only. Both paths use fresh pinned TLS,
// the same approved topology and real journal writes. No dial time is
// included. Run separately from race instrumentation and parallel suites.
func TestInputContextLatency(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	a, b := pairNodes(t, ctx)
	runPair(t, ctx, a, b, "clean")
	d := pairState(t, a).Document
	digest, err := d.HandoffDigest()
	if err != nil {
		t.Fatal(err)
	}
	route := v1.SeedID("route", d.Active+d.Local)
	sample := func(prepared bool) time.Duration {
		events := make(chan HandoffEvent, 1)
		run := HandoffRun{PrepareInputContexts: prepared, Plan: d, Source: d.Local, Route: route, Approved: digest, Height: 32768, Check: ctx.Err, Events: events}
		remote := run
		remote.Plan = d.Clone()
		remote.Plan.Local = d.Other()
		remote.Enter = func(context.Context, v1.Port, control.EdgeHeight) error {
			events <- HandoffEvent{Action: control.InputAction{Kind: control.InputKeyDown, Code: 30}}
			close(events)
			return nil
		}
		port := &timedPressPort{pairPort: &pairPort{make(chan uint32, 1), make(chan uint32, 1)}}
		rx := b.run
		rx.Handoff, rx.Port = &remote, port
		tx := a.run
		run.Dial = func(context.Context, string) (net.Conn, v1.PairReview, error) {
			return nil, v1.PairReview{}, v1.ErrDenied
		}
		h, e := run.snapshot(true)
		if e != nil {
			t.Fatal(e)
		}
		tx.Handoff, tx.Sending = h, true
		j, e := appsettings.OpenPairJournal(a.operations.localAppData)
		if e != nil {
			t.Fatal(e)
		}
		defer j.Close()
		left, right := net.Pipe()
		defer left.Close()
		done := make(chan error, 1)
		go func() { done <- b.operations.RunWorkspacePair(ctx, right, rx) }()
		l, e := a.operations.preparePair(ctx, left, tx, j)
		if e != nil {
			t.Fatal(e)
		}
		// The first policy check inside send returns immediately before
		// Coordinator.Commit. Timestamp its return, excluding the check itself.
		check := l.check
		var start time.Time
		l.check = func() error {
			err := check()
			if start.IsZero() {
				start = time.Now()
			}
			return err
		}
		if e = l.send(ctx, nil); e != nil {
			t.Fatal(e)
		}
		if e = <-done; e != nil {
			t.Fatal(e)
		}
		if start.IsZero() || !port.at.After(start) || len(port.down) != 1 || len(port.up) != 1 {
			t.Fatal("invalid sample")
		}
		return port.at.Sub(start)
	}
	var times [2][]time.Duration
	for i := range 204 {
		for j := range 2 {
			k := (i + j) % 2
			elapsed := sample(k == 1)
			if i >= 4 {
				times[k] = append(times[k], elapsed)
			}
		}
	}
	for i, x := range times {
		slices.Sort(x)
		t.Logf("prepared=%t n=%d p50=%v p95=%v p99=%v", i == 1, len(x), x[99], x[189], x[197])
	}
}
