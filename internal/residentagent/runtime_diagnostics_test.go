package residentagent

import (
	"github.com/0disoft/krasis/internal/transport"
	"math"
	"runtime/metrics"
	"sync"
	"testing"
	"time"
)

func TestRuntimeDiagnosticsSeparatesReadDispatchAndValidatedHeartbeat(t *testing.T) {
	d := newRuntimeDiagnostics()
	start := d.started.Add(time.Second)
	d.ObserveReadStarted(start)
	d.ObserveReadBytes(7, start.Add(time.Second))
	if s := d.snapshot(start.Add(3 * time.Second)); s.ReadAgeMicros != 3000000 || s.DispatchKind != "idle" || s.HeartbeatReceived {
		t.Fatalf("idle read=%+v", s)
	} else if s.FrameReadBytes != 7 || !s.ReadByteObserved || s.LastReadByteAgeMicros != 2000000 {
		t.Fatalf("partial frame progress=%+v", s)
	}
	d.ObserveReadCompleted(start.Add(3 * time.Second))
	d.ObserveDispatchStarted(transport.MessageInput, start.Add(3*time.Second))
	if s := d.snapshot(start.Add(5 * time.Second)); s.ReadAgeMicros != 0 || s.DispatchAgeMicros != 2000000 || s.DispatchKind != "input" || s.FramesReceived != 1 || s.HeartbeatReceived {
		t.Fatalf("stalled dispatch=%+v", s)
	}
	d.ObserveDispatchCompleted(start.Add(6 * time.Second))
	d.ObserveHeartbeatReceived("not-exported", start.Add(6*time.Second))
	d.ObserveTimerLateness(600 * time.Millisecond)
	s := d.snapshot(start.Add(7 * time.Second))
	if s.DispatchKind != "idle" || s.DispatchMaxMicros != 3000000 || s.Dispatches != 1 || s.HeartbeatReceiveAgeMicros != 1000000 || !s.HeartbeatReceived || s.TimerLateMicros != 600000 {
		t.Fatalf("completed=%+v", s)
	}
	if next := d.snapshot(start.Add(8 * time.Second)); next.Dispatches != 0 || next.DispatchMaxMicros != 0 || next.TimerLateMicros != 0 {
		t.Fatalf("interval counters repeated=%+v", next)
	}
	d.ObserveReadConnectionStarted()
	if reset := d.snapshot(start.Add(9 * time.Second)); reset.ReadByteObserved || reset.LastReadByteAgeMicros != 0 || reset.FrameReadBytes != 0 {
		t.Fatalf("new connection inherited old read progress=%+v", reset)
	}
	d.ObserveDispatchStarted(transport.MessageInput, start.Add(10*time.Second))
	d.ObserveReadConnectionStarted()
	if reset := d.snapshot(start.Add(11 * time.Second)); reset.DispatchKind != "idle" || reset.DispatchAgeMicros != 0 {
		t.Fatalf("new connection inherited old dispatch=%+v", reset)
	}
}

func TestDiagnosticTimerCannotBecomeLivenessLateness(t *testing.T) {
	d := newRuntimeDiagnostics()
	d.observeSamplerLateness(1852582 * time.Microsecond)
	d.ObserveTimerLateness(15 * time.Millisecond)
	s := d.snapshot(time.Now())
	if s.TimerLateMicros != 15000 || s.SamplerTimerLateMicros != 1852582 {
		t.Fatal("diagnostic wait was attributed to liveness", s)
	}
	if next := d.snapshot(time.Now()); next.TimerLateMicros != 0 || next.SamplerTimerLateMicros != 0 {
		t.Fatal("timer interval measurements were reused", next)
	}
}

func TestRuntimeTraceOnlyRequestedForLongTimerLateness(t *testing.T) {
	d := newRuntimeDiagnostics()
	requests := 0
	d.captureTrace = func() { t.Fatal("timer delay consumed final failure trace") }
	d.sampleTrace = func() { requests++ }
	d.ObserveTimerLateness(999 * time.Millisecond)
	if requests != 0 {
		t.Fatal("ordinary delay triggered trace")
	}
	d.ObserveTimerLateness(time.Second)
	if requests != 1 {
		t.Fatal("stall did not request trace")
	}
}

func TestRuntimeHookDiagnosticsRetainOuterSpanAcrossNestedCompletion(t *testing.T) {
	d := newRuntimeDiagnostics()
	start := d.started.Add(time.Second)
	d.ObserveHookStarted(start)
	d.ObserveHookStarted(start.Add(time.Second))
	d.ObserveHookCompleted(start.Add(2 * time.Second))
	s := d.snapshot(start.Add(3 * time.Second))
	if s.HookActiveMicros != 3000000 || s.HookCalls != 1 {
		t.Fatal("nested completion hid outer callback activity", s)
	}
	d.ObserveHookCompleted(start.Add(4 * time.Second))
	s = d.snapshot(start.Add(5 * time.Second))
	if s.HookActiveMicros != 0 || s.HookMaxMicros != 4000000 || s.HookCalls != 1 {
		t.Fatal("outer callback span or nested count lost", s)
	}
	// An unmatched completion cannot poison the following matched span.
	d.ObserveHookCompleted(start.Add(6 * time.Second))
	d.ObserveHookStarted(start.Add(7 * time.Second))
	d.ObserveHookCompleted(start.Add(8 * time.Second))
	s = d.snapshot(start.Add(9 * time.Second))
	if s.HookActiveMicros != 0 || s.HookMaxMicros != 1000000 || s.HookCalls != 2 {
		t.Fatal("unmatched completion corrupted future hook evidence", s)
	}
}

func TestRuntimeDiagnosticsReportsBoundedQueueAggregates(t *testing.T) {
	d := newRuntimeDiagnostics()
	d.ObserveSourceQueueEnqueued(1)
	d.ObserveSourceQueueEnqueued(3)
	d.ObserveSourceQueueDequeued(250 * time.Millisecond)
	d.ObserveSourceQueueCoalesced()
	d.ObserveSourceQueueDiscardedStale()
	s := d.snapshot(d.started.Add(time.Second))
	if s.QueueHighWatermark != 3 || s.QueueEnqueued != 2 || s.QueueDequeued != 1 || s.QueueCoalesced != 1 || s.QueueStaleDiscards != 1 || s.QueueMaxResidenceMicros != 250000 {
		t.Fatalf("queue aggregates=%+v", s)
	}
	next := d.snapshot(d.started.Add(2 * time.Second))
	if next.QueueHighWatermark != 0 || next.QueueEnqueued != 0 || next.QueueDequeued != 0 || next.QueueCoalesced != 0 || next.QueueStaleDiscards != 0 || next.QueueMaxResidenceMicros != 0 {
		t.Fatalf("queue counters repeated=%+v", next)
	}
}

func TestRuntimeDiagnosticsSeparatesInjectionFromDispatch(t *testing.T) {
	d := newRuntimeDiagnostics()
	start := d.started.Add(time.Second)
	d.ObserveDispatchStarted(transport.MessageInput, start)
	d.ObserveDestinationInjectionStarted(start.Add(time.Second))
	active := d.snapshot(start.Add(3 * time.Second))
	if active.DispatchAgeMicros != 3000000 || active.InjectionAgeMicros != 2000000 || active.Injections != 0 {
		t.Fatalf("active injection=%+v", active)
	}
	d.ObserveDestinationInjectionCompleted(start.Add(4 * time.Second))
	d.ObserveDispatchCompleted(start.Add(5 * time.Second))
	complete := d.snapshot(start.Add(6 * time.Second))
	if complete.InjectionAgeMicros != 0 || complete.InjectionMaxMicros != 3000000 || complete.Injections != 1 || complete.DispatchMaxMicros != 5000000 {
		t.Fatalf("completed injection=%+v", complete)
	}
	if reset := d.snapshot(start.Add(7 * time.Second)); reset.InjectionMaxMicros != 0 || reset.Injections != 0 {
		t.Fatalf("injection interval repeated=%+v", reset)
	}
	d.ObserveDestinationInjectionStarted(start.Add(8 * time.Second))
	d.ObserveReadConnectionStarted()
	if reset := d.snapshot(start.Add(9 * time.Second)); reset.InjectionAgeMicros != 0 {
		t.Fatalf("new connection inherited injection=%+v", reset)
	}
}

func TestRuntimeSamplingUsesHistogramDeltasAndKnownOSCounters(t *testing.T) {
	h := &metrics.Float64Histogram{Buckets: []float64{0, .00005, .0005, .005, .05, .5, math.Inf(1)}, Counts: []uint64{1, 2, 3, 4, 5, 6}}
	if got := aggregateHistogram(h); got != [6]uint64{1, 2, 3, 4, 5, 6} {
		t.Fatal(got)
	}
	d := newRuntimeDiagnostics()
	previous := runtimeSample{at: d.started, allocated: 100, cpu: 500, cpuKnown: true, gc: [6]uint64{4}}
	current := runtimeSample{at: d.started.Add(5 * time.Second), allocated: 600, heap: 50, cpu: 800, cpuKnown: true, workingSetKnown: true, workingSet: 900, gc: [6]uint64{7}, scheduler: [6]uint64{0, 3}}
	s := d.sample(current, previous)
	if s.IntervalMicros != 5000000 || s.AllocatedBytes != 500 || s.CPUMicros != 300 || s.GCPauses[0] != 3 || s.RunnableDelays[1] != 3 || s.WorkingSetBytes != 900 || !s.WorkingSetKnown {
		t.Fatalf("sample=%+v", s)
	}
	current.cpuKnown = false
	current.cpu = 0
	current.allocated = 50
	s = d.sample(current, previous)
	if s.CPUKnown || s.CPUMicros != 0 || s.AllocatedBytes != 0 {
		t.Fatalf("unknown/reset counters fabricated=%+v", s)
	}
	read := newRuntimeSampler()
	actual := read()
	if actual.heap == 0 || actual.allocated == 0 || actual.at.IsZero() {
		t.Fatalf("runtime metrics unavailable=%+v", actual)
	}
}

func TestRuntimeObserverIsAllocationFreeAndRaceSafe(t *testing.T) {
	d := newRuntimeDiagnostics()
	now := time.Now()
	if n := testing.AllocsPerRun(100, func() {
		d.ObserveReadStarted(now)
		d.ObserveReadCompleted(now)
		d.ObserveDispatchStarted(transport.MessageInput, now)
		d.ObserveDispatchCompleted(now)
	}); n != 0 {
		t.Fatalf("callback allocations=%v", n)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				d.ObserveHeartbeatSent("", time.Now())
				d.ObserveTimerLateness(time.Millisecond)
				d.snapshot(time.Now())
			}
		}()
	}
	wg.Wait()
}

func TestHookTimingDistinguishesIdleFromRawProgressDuringCallback(t *testing.T) {
	d := newRuntimeDiagnostics()
	start := d.started.Add(time.Second)
	if s := d.snapshot(start); s.HookObserved || s.RawInputs != 0 || s.HookCalls != 0 {
		t.Fatal("idle fabricated progress")
	}
	d.ObserveHookStarted(start)
	d.ObserveRawInput(start.Add(time.Second))
	s := d.snapshot(start.Add(time.Second))
	if s.HookActiveMicros != 1000000 || s.RawInputs != 1 || s.HookCalls != 0 {
		t.Fatalf("stalled callback=%+v", s)
	}
	d.ObserveHookCompleted(start.Add(2 * time.Second))
	s = d.snapshot(start.Add(3 * time.Second))
	if s.HookCalls != 1 || s.HookMaxMicros != 2000000 || s.LastHookAgeMicros != 1000000 || !s.HookObserved || s.HookActiveMicros != 0 {
		t.Fatalf("completed callback=%+v", s)
	}
}

func TestInputIntervalHistogramStages(t *testing.T) {
	d := newRuntimeDiagnostics()
	at := time.Now().Add(time.Millisecond)
	for _, us := range []int{0, 250, 251, 1000, 1001, 8000, 15000, 30000, 100000, 100001} {
		d.ObserveSourceQueueDequeued(time.Duration(us) * time.Microsecond)
	}
	d.ObserveDispatchStarted(transport.MessageInput, at)
	d.ObserveDestinationInjectionStarted(at.Add(time.Millisecond))
	d.ObserveDestinationInjectionCompleted(at.Add(3 * time.Millisecond))
	d.ObserveDispatchCompleted(at.Add(7 * time.Millisecond))
	s := d.snapshot(at.Add(time.Second))
	if s.QueueTimes != [8]uint64{2, 2, 1, 1, 1, 1, 1, 1} || s.InjectionTimes[2] != 1 || s.InputDispatchTimes[3] != 1 {
		t.Fatal(s)
	}
	if next := d.snapshot(at.Add(2 * time.Second)); next.QueueTimes != [8]uint64{} || next.InjectionTimes != [8]uint64{} || next.InputDispatchTimes != [8]uint64{} {
		t.Fatal("reused old samples")
	}
}

func BenchmarkInputLatencyBucket(b *testing.B) {
	var h latencyHistogram
	b.ReportAllocs()
	for b.Loop() {
		h.record(15000)
	}
}

func TestIntervalPercentileCaps(t *testing.T) {
	for _, tc := range []struct {
		counts [8]uint64
		want   [2]int64
	}{
		{[8]uint64{}, [2]int64{}},
		{[8]uint64{95, 4, 0, 0, 0, 0, 0, 1}, [2]int64{250, 1000}},
		{[8]uint64{94, 4, 0, 0, 0, 0, 0, 2}, [2]int64{1000, -1}},
		{[8]uint64{0, 0, 0, 0, 0, 0, 0, 1}, [2]int64{-1, -1}},
	} {
		if got := percentileCaps(tc.counts); got != tc.want {
			t.Fatal(tc, got)
		}
	}
}
