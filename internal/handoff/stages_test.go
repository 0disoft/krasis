package handoff

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestStagesUseMeasuredEndpointsOnly(t *testing.T) {
	var w TimingWindow
	_, ctx, out := collected(t)
	p := Begin(ctx, "source", "session", "epoch", time.Now())
	base := getAttempt(p).request
	getAttempt(p).started = base.Add(-time.Millisecond)
	Record(p, BoundaryToBegin, time.Millisecond)
	Record(p, CaptureActivate, 0)
	RequestWritten(p, base.Add(3*time.Millisecond))
	recordGrantRead(WithControlRead(p, base.Add(15*time.Millisecond)), base.Add(18*time.Millisecond))
	_, done := Input(ctx, "source")
	done(nil)
	Finish(p, "ok")
	w.Observe((*out)[0])
	got := w.Stages()
	if got.Boundary.Mean != 16000 || got.Exchange.Mean != 12000 || got.Capture.Count != 1 || got.Capture.Max != 0 || got.Entry.Count != 0 || w.Report().P95 != 12000 {
		t.Fatal(got)
	}
}

func TestStagesCountOnlyFirstAppliedDispatch(t *testing.T) {
	for _, tc := range []struct {
		applied bool
		err     error
		want    int
	}{{false, nil, 0}, {true, context.Canceled, 0}, {true, nil, 1}} {
		_, ctx, out := collected(t)
		p := Begin(ctx, "receiver", "session", "epoch", time.Now().Add(-time.Second))
		Record(p, EntryPrepare, time.Millisecond)
		x, done := Input(ctx, "receiver")
		if tc.applied {
			Applied(x)
		}
		done(tc.err)
		Finish(p, "ok")
		var w TimingWindow
		s := (*out)[0]
		w.Observe(s)
		s.Incomplete = true
		w.Observe(s)
		got := w.Stages()
		if got.Entry.Count != 1 || got.Dispatch.Count != tc.want || got.First.Count != tc.want || tc.want == 1 && got.First.Mean < 1000000 {
			t.Fatal(tc, got)
		}
	}
}

func TestStageWindowRollingRank(t *testing.T) {
	var w stageWindow
	w.add(5000)
	for i := int64(1); i <= 128; i++ {
		w.add(i)
	}
	w.add(-1)
	w.add(Window.Microseconds() + 1)
	if got := w.distribution(); got != (Distribution{128, 65, 122, 128}) {
		t.Fatal(got)
	}
	for range 128 {
		w.add(Window.Microseconds())
	}
	if got := w.distribution(); got.Mean != 120000000 {
		t.Fatal(got)
	}
}

func TestFilePressureUsesOnlySlowCompletedSourceHandoffs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w TimingWindow
		s := Summary{Role: "receiver", End: "ok", transitionMeasured: true, transition: 90000}
		w.Observe(s)
		s.Role = "source"
		s.Incomplete = true
		w.Observe(s)
		if w.InputPressure() {
			t.Fatal("unrelated sample")
		}
		s.Incomplete = false
		w.Observe(s)
		if !w.InputPressure() {
			t.Fatal("slow grant ignored")
		}
		time.Sleep(10 * time.Second)
		if w.InputPressure() {
			t.Fatal("stale pressure")
		}
	})
}
