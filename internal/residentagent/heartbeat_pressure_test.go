package residentagent

import (
	"testing"
	"time"
)

func TestHeartbeatPressureAndRecovery(t *testing.T) {
	d := newRuntimeDiagnostics()
	start := time.Now()
	d.ObserveHeartbeatReceived("active", start)
	for i := 1; i <= 3; i++ {
		at := start.Add(time.Duration(i) * productHeartbeatInterval)
		d.ObserveHeartbeatSent("active", at)
		if d.pressure.yielding(at) != (i == 3) {
			t.Fatal("unexpected pressure at tick", i)
		}
	}
	at := start.Add(time.Second)
	d.ObserveHeartbeatReceived("active", at)
	for i := 0; i < 4; i++ {
		if !d.pressure.yielding(at) {
			t.Fatal("premature recovery", i)
		}
		at = at.Add(productHeartbeatInterval)
		d.ObserveHeartbeatReceived("active", at)
	}
	if d.pressure.yielding(at) {
		t.Fatal("healthy pulse train did not recover")
	}
	at = at.Add(500 * time.Millisecond)
	d.ObserveHeartbeatReceived("active", at)
	if !d.pressure.yielding(at) || d.pressure.yielding(at.Add(productPeerTimeout)) {
		t.Fatal("stale or missing pressure")
	}
	d.ObserveHeartbeatReceived("replacement", at.Add(time.Millisecond))
	d.ObserveHeartbeatReceived("active", at)
	if d.pressure.yielding(at.Add(time.Millisecond)) || d.pressure.latest.Load().session != "replacement" {
		t.Fatal("previous lease contaminated replacement")
	}
	d.ObserveReadConnectionStarted()
	if d.pressure.latest.Load() != nil {
		t.Fatal("reused old connection evidence")
	}
}
