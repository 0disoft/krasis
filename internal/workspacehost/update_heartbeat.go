package workspacehost

import (
	"context"
	"sync"
	"time"
)

// At most one observation in flight. Disk/package inspection never blocks
// connection refresh and has no authority over the updater.
type updateReporter struct {
	mu                   sync.Mutex
	next                 time.Time
	phase                string
	checked              time.Time
	installed, candidate int
}

// A hidden WebView can stop running its JavaScript timers. Keep the native
// app report alive without extending the agent's 15-second expiry.
func runDesktopHeartbeat(ctx context.Context, report func()) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		report()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (r *updateReporter) submit(ctx context.Context, phase string, send func(context.Context, bool) bool) {
	if ctx.Err() != nil || !r.mu.TryLock() {
		return
	}
	now := time.Now()
	if r.phase == phase && now.Before(r.next) {
		r.mu.Unlock()
		return
	}
	refreshDisk := r.phase != phase || now.Sub(r.checked) >= time.Minute
	r.next, r.phase = now.Add(4*time.Second), phase
	go func() {
		defer r.mu.Unlock()
		attempt, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if send(attempt, refreshDisk) && refreshDisk {
			r.checked = now
		}
	}()
}
