package residentagent

import (
	"context"
	"runtime"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/launchrecord"
	"github.com/0disoft/krasis/internal/peerupdate"
)

// A faulted agent cannot admit a new session itself. Wake the desktop's
// bounded recovery watcher once, without clearing the fault or forcing input.
func (o *Operations) faultTarget(now time.Time, peers map[string]peerupdate.RetrySignal) appsettings.Resume {
	o.mu.Lock()
	defer o.mu.Unlock()
	p := o.recoverablePeer
	signal := peers[p.Fingerprint]
	if o.automaticUIStarted.Load() || !o.sessionFaulted || o.sessionDone != nil || o.localAppData == "" || o.root.Err() != nil ||
		o.lastStopReason != "" || o.manualStop || o.updateApplying || o.maintenancePaused || o.desktopChanging || o.switchHold || o.inputSwitch != nil || o.guardExitPendingLocked() ||
		p.ManualStop || p.Alias == "" || p.Fingerprint == "" || signal.Since.IsZero() || signal.Seen.After(now) || now.Sub(signal.Seen) > 6*time.Second || signal.Seen.Sub(signal.Since) < 6*time.Second {
		return appsettings.Resume{}
	}
	saved, err := appsettings.LoadResume(o.localAppData)
	if err != nil || saved != p {
		return appsettings.Resume{}
	}
	record, ok := o.updatePeer(p.Fingerprint)
	if !ok || !record.AllowInboundControl || record.Alias != p.Alias {
		return appsettings.Resume{}
	}
	return p
}

func (o *Operations) recoverFaultUI(ctx context.Context, now time.Time, peers map[string]peerupdate.RetrySignal, signals func(time.Time) map[string]peerupdate.RetrySignal, verify func(context.Context, func(string) error) error) bool {
	p := o.faultTarget(now, peers)
	if p.Fingerprint == "" || ctx.Err() != nil {
		return false
	}
	token, err := appsettings.RecoveryToken(o.localAppData)
	if err != nil || runtime.GOOS == "windows" && !appsettings.RecoveryCurrent(o.localAppData, token) {
		return false
	}
	check, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	err = verify(check, func(path string) error {
		at := time.Now()
		fresh := signals(at)
		current, err := appsettings.RecoveryToken(o.localAppData)
		if err != nil || current != token || fresh[p.Fingerprint].Since != peers[p.Fingerprint].Since || o.faultTarget(at, fresh) != p || check.Err() != nil {
			return peerupdate.ErrDenied
		}
		if runtime.GOOS == "windows" {
			if !appsettings.RecoveryCurrent(o.localAppData, token) {
				return peerupdate.ErrDenied
			}
			if !o.automaticUIStarted.CompareAndSwap(false, true) {
				return peerupdate.ErrDenied
			}
			return launchrecord.StartRecovery(path, token)
		}
		return launchrecord.Start(path)
	})
	if err != nil {
		o.log.Event("peer_fault_ui_failed")
	} else {
		o.log.Event("peer_fault_ui_requested")
	}
	return true
}
