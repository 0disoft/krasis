package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/cleanupresult"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/wininput"
)

type grantTimeoutHook struct {
	request <-chan error
	cancel  context.CancelFunc
	starts  int
}

func (h *grantTimeoutHook) RunWithBoundary(ctx context.Context, _ *wininput.SourceSession, b wininput.BoundaryObserver, ready func()) error {
	h.starts++
	ready()
	if h.starts == 2 {
		h.cancel()
		<-ctx.Done()
		return ctx.Err()
	}
	if err := b.Observe(control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}, 99); err != nil {
		return err
	}
	select {
	case err := <-h.request:
		if err != nil {
			return err
		}
		return cleanupresult.Confirm(errors.New("grant timed out after verified capture pause"))
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestSupervisorReconnectsAfterPausedPendingGrant(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	first, remote := openConnectionPair(t)
	defer remote.Close()
	second, next := openConnectionPair(t)
	defer next.Close()
	request := make(chan error, 1)
	go func() {
		for range 2 {
			frame, err := remote.ReadFrame()
			if err != nil {
				request <- err
				return
			}
			command, err := transport.DecodeControlPayload(frame.Payload)
			if err != nil {
				request <- err
				return
			}
			if command.Kind == transport.ControlPrepareInput {
				continue
			}
			if command.Kind == transport.ControlLeaseRequest {
				request <- nil
				return
			}
			break
		}
		request <- errors.New("missing lease request")
	}()
	hook := &grantTimeoutHook{request: request, cancel: cancel}
	source := &scriptedSource{outcomes: []sourceOutcome{{connection: first}, {connection: second}}}
	waits := 0
	err := RunSupervisor(ctx, SupervisorConfig{
		Session: DefaultConfig(control.BoundaryConfig{Edge: control.ScreenEdgeRight, ScreenWidth: 100, RearmDistance: 10}),
		Backoff: DefaultBackoffPolicy(), Now: time.Now, Wait: func(ctx context.Context, _ time.Duration) error {
			waits++
			if waits > 1 {
				return errors.New("unexpected extra retry")
			}
			return ctx.Err()
		},
	}, SupervisorDependencies{Source: source, Hook: hook, Input: newTestInput(false), Effects: noopEffects{}, Authorizer: acceptingAuthorizer{}, RunSession: RunSession})
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrRecoveryUnverified) || hook.starts != 2 || source.nextCalls != 2 || waits != 1 {
		t.Fatalf("starts=%d calls=%d waits=%d err=%v", hook.starts, source.nextCalls, waits, err)
	}
}
