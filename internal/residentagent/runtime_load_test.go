package residentagent

import (
	"context"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/transport"
)

func TestLoadWindowRetainsThirtySecondsAndFinalPartial(t *testing.T) {
	l := &sessionLoad{begin: 1}
	for i := 1; i <= 40; i++ {
		w := productlog.GCWindow{BeginMicros: l.begin, EndMicros: l.begin + 1_000_000}
		w.GCPauses[3] = 1
		w.Runnable[5] = 1
		l.depth.Store(int64(i))
		l.sample(w, productlog.HostLoad{AtMicros: w.EndMicros, CPUKnown: true, CPUPercent: 91})
	}
	l.residence.Store(500)
	got := l.snapshot(40_500_001, productlog.HostLoad{AtMicros: 41_000_000})
	if len(got) != 31 || got[0].Depth != 11 || got[0].GC != 4 || got[0].Scheduler != 6 || got[29].Host.CPUPercent != 91 || got[30].Host.CPUKnown || got[30].End != 40_500_001 || got[30].Residence != 500 || got[30].Depth != 0 {
		t.Fatal(got)
	}
}

func TestLoadTerminationKeepsOriginalSessionAndTiming(t *testing.T) {
	d := newRuntimeDiagnostics()
	d.started = time.Now().Add(-time.Second)
	d.ObserveReadConnectionStarted()
	start := time.Now()
	d.ObserveTimerLateness(300 * time.Millisecond)
	d.ObserveInputQueueDepth(62)
	d.ObserveInputQueueDepth(2)
	d.ObserveInputQueueWait(time.Millisecond)
	d.ObserveDispatchStarted(transport.MessageInput, start)
	d.ObserveDestinationInjectionStarted(start)
	d.ObserveDestinationInjectionCompleted(start.Add(3 * time.Millisecond))
	d.ObserveDispatchCompleted(start.Add(4 * time.Millisecond))
	for i, us := range []int{0, 123, 456, 800} {
		d.ObserveHeartbeatSend(peer.HeartbeatStage(i), start.Add(time.Duration(us)*time.Microsecond))
		d.ObserveHeartbeatReceive(peer.HeartbeatStage(i), start.Add(time.Duration(us)*time.Microsecond))
	}
	d.ObserveHeartbeatReceived("session", start)
	time.Sleep(2 * time.Millisecond)
	d.ObserveFailure(time.Now(), "fault_heartbeat_timeout")
	d.ObserveReadConnectionStarted()
	d.ObserveInputQueueDepth(64)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sink := &gcTestSink{}
	d.run(ctx, sink)
	if len(sink.trails) != 1 || len(sink.trails[0].Load) != 1 || sink.trails[0].LoadSignal != "local_tick_late" {
		t.Fatal(sink)
	}
	w := sink.trails[0].Load[0]
	if w.Tick != 300000 || w.Gate != 123 || w.Write != 344 || w.Sent != 1 || w.Received != 1 || w.Receive != 800 || w.Depth != 62 || w.Residence != 1000 || w.Injection != 3000 || w.Dispatch != 4000 {
		t.Fatal(w)
	}
}

func TestLoadSignalsUseDirectEvidenceAndRejectStaleCPU(t *testing.T) {
	const end = 10_000_000
	w := productlog.LoadWindow{Begin: end - 1_000_000, End: end, Tick: 250000, Host: productlog.HostLoad{AtMicros: end, CPUPercent: 95, CPUKnown: true}}
	for _, tc := range []struct{ fault, network, want string }{
		{"fault_heartbeat_timeout", "", "cpu_busy_tick_late"},
		{"fault_input_queue_timeout", "", "input_backlog"},
		{"fault_source_hook_failed", "", "native_input"},
		{"fault_injection_not_applied", "", "native_input"},
		{"fault_read_io_failure", "network_reset", "network_error"},
	} {
		if got := loadSignal(gcFailureTrigger{notified: end, fault: tc.fault, network: tc.network}, productlog.LoadWindows{w}); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	if got := loadSignal(gcFailureTrigger{notified: end + 2_000_000}, productlog.LoadWindows{w}); got != "unknown" {
		t.Fatal(got)
	}
	w.Host.AtMicros = w.Begin - 1
	if got := loadSignal(gcFailureTrigger{notified: end}, productlog.LoadWindows{w}); got != "local_tick_late" {
		t.Fatal(got)
	}
	if got := loadSignal(gcFailureTrigger{fault: "fault_heartbeat_timeout"}, nil); got != "unknown" {
		t.Fatal(got)
	}
}

func TestLoadCallbacksAllocationFree(t *testing.T) {
	d := newRuntimeDiagnostics()
	d.ObserveReadConnectionStarted()
	if n := testing.AllocsPerRun(100, func() {
		d.ObserveInputQueueDepth(64)
		d.ObserveInputQueueWait(time.Second)
		d.ObserveTimerLateness(time.Second)
		for stage := peer.HeartbeatStart; stage <= peer.HeartbeatComplete; stage++ {
			d.ObserveHeartbeatSend(stage, time.Now())
		}
	}); n != 0 {
		t.Fatal(n)
	}
}
