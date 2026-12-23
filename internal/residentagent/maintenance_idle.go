package residentagent

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/localapi"
)

const maintenanceIdleMinimum = time.Minute
const maintenanceSampleAge = 1500 * time.Millisecond
const fileInputIdleMinimum = 3 * time.Second

type desktopIdleEvidence struct {
	active     atomic.Pointer[time.Time]
	sample     atomic.Pointer[time.Time]
	fileSample atomic.Pointer[time.Time]
}

func (e *desktopIdleEvidence) run(ctx context.Context, measure func(context.Context) (time.Duration, bool)) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	defer e.active.Store(nil)
	defer e.sample.Store(nil)
	defer e.fileSample.Store(nil)
	for ctx.Err() == nil {
		// Bound age from the start of measurement, not from a late response.
		at := time.Now()
		idle, known := measure(ctx)
		if known && idle < maintenanceIdleMinimum {
			e.active.Store(&at)
		} else {
			e.active.Store(nil)
		}
		if known && idle >= maintenanceIdleMinimum {
			e.sample.Store(&at)
		} else {
			e.sample.Store(nil)
		}
		if known && idle >= fileInputIdleMinimum {
			e.fileSample.Store(&at)
		} else {
			e.fileSample.Store(nil)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (e *desktopIdleEvidence) fresh(now time.Time) bool {
	at := e.sample.Load()
	return at != nil && now.Sub(*at) >= 0 && now.Sub(*at) <= maintenanceSampleAge
}

// Use the existing observation and lease state without acquiring any file lock.
func (o *Operations) fileInputIdle() bool {
	if o.log.InputPressure() {
		return false
	}
	at := o.desktopIdle.fileSample.Load()
	if at == nil {
		return false
	}
	if age := time.Since(*at); age < 0 || age > maintenanceSampleAge {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.root.Err() == nil && !o.desktopChanging && !o.updateApplying && !o.sessionFaulted &&
		(o.sessionDone == nil || o.sessionState == "CONNECTED" && o.maintenanceLeaseIdle != nil && o.maintenanceLeaseIdle())
}

// Only the paired peer of the current input session receives a readiness bit.
// Missing evidence is false. We do not exchange input events or idle times.
func (o *Operations) advertiseMaintenanceIdle(peer string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.maintenanceSessionLocked(peer) && o.maintenanceLeaseIdle != nil && o.maintenanceLeaseIdle()
}

func (o *Operations) maintenanceSessionLocked(peer string) bool {
	if p, ok := o.pairing.(interface{ Active() bool }); ok && p.Active() {
		return false
	}
	return !o.yieldFileTraffic() && (o.updates == nil || o.updates.FilesReadyForMaintenance()) &&
		peer != "" && o.sessionFingerprint == peer && o.sessionDone != nil &&
		o.sessionStop != nil && o.sessionState == "CONNECTED" && o.resumeState == "SAVED" && o.root.Err() == nil &&
		!o.manualStop && !o.desktopChanging && !o.updateApplying && !o.sessionFaulted &&
		o.desktopIdle.fresh(time.Now())
}

func (o *Operations) idleMaintenancePause(ctx context.Context, peer string) (localapi.OperationResult, error) {
	if ctx == nil || ctx.Err() != nil {
		return rejected("invalid_request"), nil
	}
	// The claim can never refer to a new alias, unpaired device, or another
	// connection. Trust revocation and the selected session are also fenced by
	// the ordinary session owner and the authenticated management channel.
	if _, ok := o.updatePeer(peer); !ok {
		return rejected("idle_maintenance_busy"), nil
	}
	o.mu.Lock()
	if !o.maintenanceSessionLocked(peer) || o.maintenanceLeasePause == nil || o.peerMaintenanceIdle == nil ||
		!o.peerMaintenanceIdle(peer, time.Now()) {
		o.mu.Unlock()
		return rejected("idle_maintenance_busy"), nil
	}
	done, outcome := o.sessionDone, o.sessionOutcome
	paused := false
	o.maintenanceLeasePause(func() {
		// Recheck after acquiring the input lease gate, just before cancelling.
		if ctx.Err() != nil || o.yieldFileTraffic() || !o.desktopIdle.fresh(time.Now()) || !o.peerMaintenanceIdle(peer, time.Now()) ||
			(o.updates != nil && !o.updates.FilesReadyForMaintenance()) {
			return
		}
		o.lastStopReason = ""
		o.sessionState = "DISCONNECTING"
		o.maintenancePaused = true
		o.sessionStop(agent.ErrIdleMaintenance)
		paused = true
	})
	o.mu.Unlock()
	if !paused {
		return rejected("idle_maintenance_busy"), nil
	}
	o.log.Event("idle_maintenance_pause")
	return o.awaitDisconnect(ctx, done, outcome, nil)
}

func (observer *sessionObserver) observeMaintenanceLease(idle func() bool, pause func(func()) bool) {
	o := observer.operations
	o.mu.Lock()
	defer o.mu.Unlock()
	if observer.currentLocked() {
		o.maintenanceLeaseIdle, o.maintenanceLeasePause = idle, pause
	}
}

// Report a reason only to this desktop. Unknown evidence is not proof of input.
func (o *Operations) maintenanceHold(peer string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.updates != nil && !o.updates.FilesReadyForMaintenance() {
		return "FILES"
	}
	if o.sessionFingerprint != peer || o.sessionState != "CONNECTED" {
		return ""
	}
	now := time.Now()
	if at := o.desktopIdle.active.Load(); at != nil && now.Sub(*at) >= 0 && now.Sub(*at) <= maintenanceSampleAge {
		return "INPUT"
	}
	if !o.desktopIdle.fresh(now) || o.maintenanceLeaseIdle == nil {
		return ""
	}
	if !o.maintenanceLeaseIdle() {
		return "INPUT"
	}
	if o.peerMaintenanceIdle != nil && !o.peerMaintenanceIdle(peer, now) {
		return "PEER"
	}
	return ""
}

// This preflight never pauses input. The workspace separately verifies
// readiness again before handing over to a newly installed executable.
func (o *Operations) aptIdle() bool {
	if o.yieldFileTraffic() {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.sessionDone == nil {
		if p, ok := o.pairing.(interface{ Active() bool }); ok && p.Active() {
			return false
		}
		return o.root.Err() == nil && !o.sessionFaulted && !o.desktopChanging && !o.updateApplying &&
			o.desktopIdle.fresh(time.Now()) && (o.updates == nil || o.updates.FilesReadyForMaintenance())
	}
	peer := o.sessionFingerprint
	return o.maintenanceSessionLocked(peer) && o.maintenanceLeaseIdle != nil && o.maintenanceLeaseIdle() &&
		o.peerMaintenanceIdle != nil && o.peerMaintenanceIdle(peer, time.Now())
}
