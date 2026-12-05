//go:build linux

package winlifecycle

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agentlifecycle"
)

func TestLinuxInputMonitorRecoversOnlyAfterFreshSafeSnapshots(t *testing.T) {
	for _, locked := range []bool{false, true} {
		name := "fresh-unlocked"
		if locked {
			name = "fresh-locked"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			lockerBus := newFakeDesktopBus()
			const owner = ":1.53"
			lockerBus.owners["org.gnome.ScreenSaver"] = owner
			locker, err := startDesktopLockerOnBus(ctx, lockerBus)
			if err != nil {
				t.Fatal(err)
			}
			logind := newFakeLoginBus()
			root, shutdown := context.WithCancel(ctx)
			gate := agentlifecycle.NewInputGate()
			gate.SetReady(true)
			m := &LinuxMonitor{bus: logind, locker: locker, owner: ":1.5", session: testSession, uid: 1000,
				input: gate, ctx: root, cancel: shutdown, events: make(chan agentlifecycle.Event, 2), done: make(chan struct{})}
			ticks, next := make(chan time.Time), make(chan time.Duration)
			go m.watch(ticks, func(delay time.Duration) {
				select {
				case next <- delay:
				case <-root.Done():
				}
			})
			t.Cleanup(func() { _ = m.Close() })
			lifecycle, err := agentlifecycle.Start(ctx, func() (agentlifecycle.Monitor, error) { return m, nil })
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = lifecycle.Close() })
			input, revoke := context.WithCancelCause(ctx)
			defer revoke(nil)
			release, err := lifecycle.InputGate().Admit(input, revoke)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			poll := func(want time.Duration) {
				t.Helper()
				select {
				case ticks <- time.Now():
				case <-ctx.Done():
					t.Fatal("poll was not consumed")
				}
				select {
				case got := <-next:
					if got != want {
						t.Fatalf("next delay %s, want %s", got, want)
					}
				case <-ctx.Done():
					t.Fatal("poll did not complete")
				}
			}
			lockerBus.activeErr = context.DeadlineExceeded
			poll(linuxSafetyRetry)
			if !errors.Is(context.Cause(input), agentlifecycle.ErrInputMonitorUnavailable) || lifecycle.Context().Err() != nil {
				t.Fatalf("input must be revoked without stopping the agent: input=%v agent=%v", context.Cause(input), context.Cause(lifecycle.Context()))
			}
			poll(linuxSafetyRetry)
			wait, stop := context.WithTimeout(ctx, 20*time.Millisecond)
			defer stop()
			attempt, stopAttempt := context.WithCancelCause(wait)
			defer stopAttempt(nil)
			if _, err := lifecycle.InputGate().Admit(attempt, stopAttempt); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("admitted new input during outage: %v", err)
			}
			lockerBus.activeErr = nil
			lockerBus.active[owner] = locked
			if locked {
				poll(linuxSafetyRetry)
				select {
				case <-lifecycle.Context().Done():
					if lifecycle.Event() != agentlifecycle.EventSessionLock {
						t.Fatalf("confirmed lock did not follow existing lifecycle behavior: %v", lifecycle.Event())
					}
				case <-ctx.Done():
					t.Fatal("confirmed lock did not stop the lifecycle")
				}
				return
			}
			poll(linuxSafetyPoll)
			fresh, revokeFresh := context.WithCancelCause(ctx)
			defer revokeFresh(nil)
			unbind, err := lifecycle.InputGate().Admit(fresh, revokeFresh)
			if err != nil {
				t.Fatal(err)
			}
			defer unbind()
			if fresh.Err() != nil || input.Err() == nil || lifecycle.Context().Err() != nil {
				t.Fatal("recovery did not admit only the new input attempt")
			}
		})
	}
}
