package agentlifecycle

import (
	"context"
	"errors"
	"sync"
)

var ErrInputMonitorUnavailable = errors.New("desktop input safety cannot be verified")

// InputGate is independent of the resident process lifetime. Losing a trusted
// desktop snapshot revokes all admitted input attempts before another can start.
type InputGate struct {
	mu       sync.Mutex
	ready    bool
	closed   bool
	changed  chan struct{}
	attempts map[*inputAttempt]struct{}
	observe  func(bool)
}

type inputAttempt struct{ cancel context.CancelCauseFunc }

func NewInputGate() *InputGate {
	return &InputGate{changed: make(chan struct{}), attempts: make(map[*inputAttempt]struct{})}
}

// SetObserver registers a non-reentrant observer for subsequent state changes.
func (g *InputGate) SetObserver(observe func(bool)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.observe = observe
}

func (g *InputGate) SetReady(ready bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.ready == ready {
		return
	}
	g.ready = ready
	if !ready {
		g.revoke(ErrInputMonitorUnavailable)
	}
	g.broadcast()
	if g.observe != nil {
		g.observe(ready)
	}
}

func (g *InputGate) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.closed {
		g.closed = true
		g.revoke(context.Canceled)
		g.broadcast()
	}
}

func (g *InputGate) revoke(cause error) {
	for attempt := range g.attempts {
		attempt.cancel(cause)
		delete(g.attempts, attempt)
	}
}

func (g *InputGate) broadcast() {
	close(g.changed)
	g.changed = make(chan struct{})
}

// Admit waits for verified state and binds the attempt's cancellation under
// the same lock used to revoke it. A revoked attempt is never rearmed.
func (g *InputGate) Admit(ctx context.Context, cancel context.CancelCauseFunc) (release func(), err error) {
	for {
		g.mu.Lock()
		if ctx.Err() != nil {
			g.mu.Unlock()
			return nil, context.Cause(ctx)
		}
		if g.closed {
			g.mu.Unlock()
			return nil, context.Canceled
		}
		if g.ready {
			attempt := &inputAttempt{cancel: cancel}
			g.attempts[attempt] = struct{}{}
			g.mu.Unlock()
			return func() {
				g.mu.Lock()
				defer g.mu.Unlock()
				delete(g.attempts, attempt)
			}, nil
		}
		changed := g.changed
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-changed:
		}
	}
}
