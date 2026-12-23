package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/cleanupresult"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/wininput"
)

func TestSourceFocusReturnReusesAuthenticatedConnection(t *testing.T) {
	exerciseRepeatCrossing(t, false)
}
func TestCaptureRestartReusesAuthenticatedConnection(t *testing.T) {
	exerciseRepeatCrossing(t, true)
}
func exerciseRepeatCrossing(t *testing.T, stall bool) {
	left, right := openConnectionPair(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 2)
	received := make(chan struct{})
	returned := make(chan struct{})
	hook := &focusReturnHook{stall: stall, received: received, returned: returned}
	rightInput := &crossingInput{testInput: newTestInput(false)}
	config := DefaultConfig(control.BoundaryConfig{Edge: control.ScreenEdgeRight, ScreenWidth: 100, RearmDistance: 10})
	go func() {
		_, err := RunSession(ctx, config, Dependencies{Connection: left, Hook: hook, Input: newTestInput(false), Effects: noopEffects{}, Authorizer: acceptingAuthorizer{}})
		done <- err
	}()
	go func() {
		_, err := RunSession(ctx, config, Dependencies{Connection: right, Hook: &idleHook{}, Input: rightInput, Effects: noopEffects{}, Authorizer: acceptingAuthorizer{}})
		done <- err
	}()
	for range 2 {
		select {
		case <-rightInput.moves:
			received <- struct{}{}
		case err := <-done:
			t.Fatal("connection ended before repeat crossing", err)
		case <-ctx.Done():
			t.Fatal("repeat crossing timed out")
		}
	}
	select {
	case <-returned:
	case <-ctx.Done():
		t.Fatal("local return did not complete")
	}
	cancel()
	for range 2 {
		if err := <-done; !errors.Is(err, context.Canceled) && !errors.Is(err, peer.ErrPeerRemoteEOF) {
			t.Fatal(err)
		}
	}
	if stall && rightInput.edges != "DUdu" {
		t.Fatalf("unexpected key sequence across restart %q", rightInput.edges)
	}
}

// The remote key-down is still held when capture retires. Its synthetic
// release must precede the next grant's different key, exactly once.
type crossingInput struct {
	*testInput
	edges string
}

func (r *crossingInput) Press(_ context.Context, k control.PressedToken) error {
	switch k.Code {
	case 30:
		r.edges += "D"
	case 31:
		r.edges += "d"
	default:
		return errors.New("unexpected key press")
	}
	return nil
}
func (r *crossingInput) Release(_ context.Context, k control.PressedToken) error {
	switch k.Code {
	case 30:
		r.edges += "U"
	case 31:
		r.edges += "u"
	default:
		return errors.New("unexpected key release")
	}
	return nil
}

type focusReturnHook struct {
	received, returned chan struct{}
	stall              bool
	crossings          int
}

func (hook *focusReturnHook) RunWithBoundary(ctx context.Context, session *wininput.SourceSession, boundary wininput.BoundaryObserver, ready func()) error {
	ready()
	wait := func(condition func() bool) error {
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for !condition() {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
		}
		return nil
	}
	for hook.crossings < 2 {
		hook.crossings++
		for _, x := range []int32{50, 99} {
			if err := boundary.Observe(control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}, x); err != nil {
				return err
			}
		}
		if err := wait(session.Active); err != nil {
			return err
		}
		if hook.stall {
			code := uint32(29 + hook.crossings)
			if !session.Offer(control.InputAction{Kind: control.InputKeyDown, Code: code}) {
				return errors.New("key rejected")
			}
			if hook.crossings == 2 && !session.Offer(control.InputAction{Kind: control.InputKeyUp, Code: code}) {
				return errors.New("release rejected")
			}
		}
		if !session.Offer(control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}) {
			return errors.New("remote input not accepted")
		}
		select {
		case <-hook.received:
		case <-ctx.Done():
			return ctx.Err()
		}
		if hook.stall && hook.crossings == 1 {
			return cleanupresult.Confirm(wininput.ErrCaptureUnresponsive)
		}
		if !session.RequestLocalReturn() {
			return errors.New("local return not accepted")
		}
		if err := wait(func() bool { return !session.LocalReturnPending() }); err != nil {
			return err
		}
	}
	close(hook.returned)
	<-ctx.Done()
	return ctx.Err()
}
