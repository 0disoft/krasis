package productpanel

import (
	"context"
	"testing"
	"time"
)

func TestStoppedServiceTickResumesConfirmedPeer(t *testing.T) {
	for _, initial := range []string{"CONNECTED", "RECONNECTING", "FAULTED"} {
		t.Run(initial, func(t *testing.T) {
			b, c, now := newResumeTest(t, nil)
			b.updatedResume = nil
			c.state = "CONNECTED"
			b.tick(now)
			c.state = initial
			state, calls := "SERVICE_RECOVERY_REQUIRED", 0
			r := &inputRefresh{attempted: true, inspect: func() string { return state }, repair: func(context.Context) error {
				calls++
				if initial != "FAULTED" && c.state != "LOCAL" {
					t.Fatal("session not paused")
				}
				c.state = "LOCAL"
				state = "READY"
				return nil
			}}
			r.setAttemptResult("ok")
			r.setState(state)
			b.InputRepairNeeded = r.repairNeeded
			b.InputRepair = r.repairStopped
			b.tick(now.Add(time.Second))
			if calls != 1 || c.connects != 1 || b.Refresh().ReconnectCode != "ok" || r.status() != "READY" {
				t.Fatal(calls, c.connects, b.Refresh(), r.status())
			}
		})
	}
}

func TestStoppedServiceTickDoesNotReplayConsentOrChangeTarget(t *testing.T) {
	for _, mode := range []string{"cancel", "failure", "changed", "manual stop", "unknown trust", "handoff", "recovered", "pending"} {
		t.Run(mode, func(t *testing.T) {
			b, c, now := newResumeTest(t, nil)
			b.updatedResume = nil
			c.state = "CONNECTED"
			state, calls := "SERVICE_STOPPED", 0
			r := &inputRefresh{inspect: func() string { return state }, repair: func(context.Context) error {
				calls++
				switch mode {
				case "cancel":
					return ErrInputRefreshCancelled
				case "failure":
					return ErrInputRefreshFailed
				case "changed":
					c.peers[0].Fingerprint = "a" + c.peers[0].Fingerprint[1:]
				case "manual stop":
					c.manualStop = true
				default:
					t.Fatal("unexpected repair")
				}
				state = "READY"
				return nil
			}}
			r.setState(state)
			b.InputRepairNeeded = r.repairNeeded
			b.InputRepair = r.repairStopped
			switch mode {
			case "unknown trust":
				c.peers[0].Fingerprint = ""
			case "handoff":
				b.updateHandedOff = true
			case "recovered":
				state = "READY"
			case "pending":
				state = "PENDING"
			}
			b.tick(now)
			switch mode {
			case "cancel", "failure":
				c.state = "CONNECTED"
				r.setState(state)
				b.tick(now.Add(2 * time.Minute))
				if calls != 1 || c.disconnects != 1 {
					t.Fatal(calls, c.disconnects)
				}
			case "manual stop", "changed":
				if calls != 1 || c.connects != 0 {
					t.Fatal(calls, c.connects)
				}
			default:
				if calls != 0 || c.disconnects != 0 {
					t.Fatal(calls, c.disconnects)
				}
			}
		})
	}
}

func TestStoppedServiceNeverInstallsIfHealthChanges(t *testing.T) {
	for _, state := range []string{"NOT_INSTALLED", "UPDATE_REQUIRED", "UNKNOWN", "PENDING"} {
		r := &inputRefresh{inspect: func() string { return state }, run: func(context.Context) error { t.Fatal("unexpected install"); return nil }, repair: func(context.Context) error { t.Fatal("unexpected repair"); return nil }}
		r.setState("SERVICE_STOPPED")
		if r.repairStopped(context.Background()) == nil {
			t.Fatal(state)
		}
	}
}

func TestStoppedServiceRechecksPairAfterHealthProbe(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	b.updatedResume = nil
	c.state = "CONNECTED"
	b.InputRepairNeeded = func(context.Context) bool {
		c.peers[0].Fingerprint = "a" + c.peers[0].Fingerprint[1:]
		return true
	}
	b.InputRepair = func(context.Context) error { t.Fatal("repaired after peer replacement"); return nil }
	b.tick(now)
	if c.disconnects != 0 || c.connects != 0 {
		t.Fatal(c.disconnects, c.connects)
	}
}

func TestStoppedServiceRepairAfterAgentRetriesExhausted(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	b.updatedResume = nil
	c.state = "CONNECTED"
	b.tick(now)
	c.state = "FAULTED"
	b.recovery.Attempts = 3
	b.recovery.diagnosed = true
	b.tick(now.Add(time.Second))
	if b.Refresh().Code != "recovery_exhausted" {
		t.Fatal(b.Refresh())
	}
	b.InputRepairNeeded = func(context.Context) bool { return true }
	b.InputRepair = func(context.Context) error { c.state = "LOCAL"; return nil }
	b.tick(now.Add(time.Minute))
	if c.connects != 1 || b.Refresh().ReconnectCode != "ok" {
		t.Fatal(c.connects, b.Refresh())
	}
}
