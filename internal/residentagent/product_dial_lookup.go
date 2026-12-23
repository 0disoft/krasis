package residentagent

import (
	"context"
	"time"
)

// The dial source belongs to one pinned peer. Keep only its last two
// authenticated endpoints in memory, including the one just saved.
func (source *boundedProductDial) remember(address string) {
	if source.recent[0] != address {
		source.recent = [2]string{address, source.recent[0]}
	}
}

func (source *boundedProductDial) path() uint64 {
	if source.pathRevision != nil {
		return source.pathRevision()
	}
	return 0
}

func (source *boundedProductDial) canDiscover(now time.Time, path uint64) bool {
	return path != source.lastPath || now.Sub(source.lastDiscovery) >= 15*time.Second
}

type addressLookup struct {
	timer     *time.Timer
	cancel    context.CancelFunc
	done      chan struct{}
	path      uint64
	at        time.Time
	started   bool
	addresses []string
	err       error
}

func (source *boundedProductDial) prefetch(ctx context.Context, address string, now func() time.Time) *addressLookup {
	delay := 500 * time.Millisecond
	path := source.path()
	// On a changed network a stale primary may silently drop SYNs.
	// Start collecting alternatives early, without racing two TLS owners.
	if path != source.lastTCPPath {
		delay = 25 * time.Millisecond
	}
	if !source.canDiscover(now().Add(delay), path) {
		return nil
	}
	run, cancel := context.WithCancel(ctx)
	l := &addressLookup{cancel: cancel, done: make(chan struct{}), path: path}
	l.timer = time.AfterFunc(delay, func() {
		defer close(l.done)
		if run.Err() != nil || source.path() != path {
			return
		}
		l.started, l.at = true, now()
		l.addresses, l.err = source.recoveryCandidates(run, address)
	})
	return l
}

// Join even on primary success so no stale lookup outlives the attempt.
func (l *addressLookup) finish(discard bool) {
	defer l.cancel()
	if !l.timer.Stop() {
		if discard {
			l.cancel()
		}
		<-l.done
	}
}

// On the first saved dial after a path change, leave time to authenticate
// a discovered address. Never shorten TLS or penalize a second slow SYN.
func (source *boundedProductDial) primaryTCPTimeout() time.Duration {
	if path := source.path(); path != source.lastTCPPath && source.discover != nil && source.save != nil {
		source.lastTCPPath = path
		return 1500 * time.Millisecond
	}
	return savedAddressTCPTimeout
}
