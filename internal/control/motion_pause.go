package control

import (
	"sync"
	"sync/atomic"
)

// Odd stamps close admission. Comparing stamps also rejects actions captured
// before a complete pause/resume cycle but still in the local source queue.
type MotionPause struct {
	Sending sync.Mutex // excludes a new fence while one reserved input is being serialized
	Stamp   atomic.Uint64
	Notify  func(bool)
	Dropped func()
}

func (p *MotionPause) Paused() bool { return p != nil && p.Stamp.Load()%2 != 0 }
func (p *MotionPause) Set(paused bool) bool {
	n := p.Stamp.Load()
	if (n%2 != 0) == paused || !p.Stamp.CompareAndSwap(n, n+1) {
		return false
	}
	if p.Notify != nil {
		p.Notify(paused)
	}
	return true
}
