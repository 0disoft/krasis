//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

// The real loopback TLS session and input worker run against a deliberately
// busy display. Record completion times at the adapter, not at enqueue.
type motionLoad struct {
	last, press time.Time
	moves       int
	intervals   []time.Duration
}

func (m *motionLoad) place(ctx context.Context, p control.PointerPath) error {
	time.Sleep(time.Millisecond)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now := time.Now()
	if !m.last.IsZero() {
		m.intervals = append(m.intervals, now.Sub(m.last))
	}
	m.last = now
	m.moves += p.Count()
	return nil
}

func TestMotionCreditLoad(t *testing.T) { testPaths(t, "session-v4", "motion-load") }
func measureMotion(t *testing.T, ctx context.Context, h previewHook, d *previewDesktop) {
	const rounds = 120
	const bursts = 12
	const moves = 8
	var clicks []time.Duration
	offer := func(a control.InputAction) {
		if !h.session.Offer(a) {
			t.Fatal("source rejected input")
		}
	}
	for i := range rounds {
		d.load.last = time.Time{}
		start := time.Now()
		for k := range bursts {
			time.Sleep(time.Until(start.Add(time.Duration(k) * time.Millisecond)))
			for range moves {
				offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 1})
			}
		}
		click := time.Now()
		offer(control.InputAction{Kind: control.InputButtonDown, Code: 1})
		offer(control.InputAction{Kind: control.InputButtonUp, Code: 1})
		for _, want := range []string{"verified", "+1", "-1"} {
			if got := previewRead(t, ctx, d.events); got != want {
				t.Fatal(got, want)
			}
		}
		if d.load.moves != (i+1)*bursts*moves || d.load.press.Before(d.load.last) {
			t.Fatal("click overtook path", i, d.load.moves)
		}
		clicks = append(clicks, d.load.press.Sub(click))
	}
	p99 := func(v []time.Duration) time.Duration {
		if len(v) < 100 {
			t.Fatal("insufficient samples", len(v))
		}
		slices.Sort(v)
		return v[(len(v)*99+99)/100-1]
	}
	t.Logf("moves=%d intervals=%d clicks=%d placement-gap-p99=%s click-p99=%s", d.load.moves, len(d.load.intervals), len(clicks), p99(d.load.intervals), p99(clicks))
}
