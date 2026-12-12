package peerupdate

import (
	"context"
	"sync"
)

// A coalesced broadcast carries only a counter. No clipboard content or peer
// identity enters notifications. Separate from payload/network ownership locks.
type clipboardChanges struct {
	mu       sync.Mutex
	revision uint64
	wake     chan struct{}
}

func (m *Manager) ClipboardChanges() (uint64, <-chan struct{}) {
	return m.clipboard.changes.snapshot()
}

func (c *clipboardChanges) snapshot() (uint64, <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.wake == nil {
		c.wake = make(chan struct{})
	}
	return c.revision, c.wake
}
func (m *Manager) clipboardChanged() { m.clipboard.changes.notify() }

func (c *clipboardChanges) notify() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.revision++
	if c.wake != nil {
		close(c.wake)
	}
	c.wake = make(chan struct{})
}
func (m *Manager) WaitClipboardChange(ctx context.Context, after uint64) uint64 {
	revision, wake := m.ClipboardChanges()
	if revision != after {
		return revision
	}
	select {
	case <-wake:
	case <-ctx.Done():
	}
	revision, _ = m.ClipboardChanges()
	return revision
}
