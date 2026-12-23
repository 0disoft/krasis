package residentagent

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestBackgroundPressureDefersMaintenanceAndExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newRuntimeDiagnostics()
		o := &Operations{root: t.Context(), updates: &peerupdate.Manager{}}
		o.heartbeatPressure.Store(&d.pressure)
		check := func(want string) {
			t.Helper()
			at := time.Now()
			o.desktopIdle.sample.Store(&at)
			v, err := o.Update(t.Context(), localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "BACKGROUND_STATUS"})
			if err != nil || v.Code != want || o.aptIdle() != (want == "ok") {
				t.Fatal(v.Code, err, o.aptIdle())
			}
		}
		check("ok")
		d.ObserveTimerLateness(100 * time.Millisecond)
		check("busy")
		time.Sleep(1500 * time.Millisecond)
		d.ObserveInputQueueDepth(16)
		time.Sleep(time.Second)
		check("busy")
		time.Sleep(time.Second)
		check("ok")
		d.ObserveInputQueueWait(30 * time.Millisecond)
		check("busy")
		d.ObserveReadConnectionStarted()
		check("ok")
	})
}

func TestAcceleratedPulseRecoveryClearsPressure(t *testing.T) {
	var p heartbeatPressure
	start := time.Now()
	p.observe("s", start, true)
	at := start.Add(time.Second)
	p.observe("s", at, true)
	for range 4 {
		if !p.yielding(at) {
			t.Fatal("premature recovery")
		}
		at = at.Add(125 * time.Millisecond)
		p.observe("s", at, true)
	}
	if p.yielding(at) {
		t.Fatal("accelerated heartbeats never restored background work")
	}
}

func TestSummaryCoalescingIsBounded(t *testing.T) {
	d := newRuntimeDiagnostics()
	at := time.Now()
	d.pressure.busy(at)
	if !d.deferSummary(at.Add(-time.Minute), at) || d.deferSummary(at.Add(-3*time.Minute), at) || d.deferSummary(at.Add(-time.Minute), at.Add(2*time.Second)) {
		t.Fatal("periodic summary was dropped or did not resume")
	}
}

func TestInputWarningRequiresSustainedInputEvidence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newRuntimeDiagnostics()
		d.ObserveReadConnectionStarted()
		check := func(want string) {
			t.Helper()
			if got := d.pressure.phase(time.Now()); got != want {
				t.Fatalf("phase = %q, want %q", got, want)
			}
		}
		for range 5 {
			d.ObserveInputQueueDepth(16)
			d.ObserveInputQueueWait(time.Second)
			d.ObserveTimerLateness(time.Second)
			d.ObserveQueuedInputDelay(29 * time.Millisecond)
			time.Sleep(100 * time.Millisecond)
		}
		check("")
		if !d.pressure.yielding(time.Now()) {
			t.Fatal("lost background protection")
		}
		for range 8 {
			d.ObserveQueuedInputDelay(30 * time.Millisecond)
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond)
		check("")
		d.ObserveDestinationInjectionStarted(time.Now())
		time.Sleep(30 * time.Millisecond)
		d.ObserveDestinationInjectionCompleted(time.Now())
		check("DELAYED")
		time.Sleep(time.Second)
		check("")
		d.ObserveQueuedInputDelay(time.Second)
		check("")
		time.Sleep(300 * time.Millisecond)
		d.ObserveQueuedInputDelay(time.Second)
		check("DELAYED")
		d.ObserveReadConnectionStarted()
		check("")
	})
}
