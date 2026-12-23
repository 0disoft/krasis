package agent

import (
	"context"
	"errors"
	"syscall"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

func TestRetryStopsForLocalTrustLoss(t *testing.T) {
	for _, cause := range []error{ErrSessionTrustMissing, ErrSessionTrustRevoked} {
		for _, active := range []bool{false, true} {
			src := &scriptedSource{outcomes: []sourceOutcome{{err: cause}}}
			if active {
				src.outcomes[0] = sourceOutcome{connection: &stubConnection{}}
			}
			err := RunSupervisor(t.Context(), SupervisorConfig{
				Session: Config{QueueCapacity: 1, Now: time.Now},
				Backoff: DefaultBackoffPolicy(), Now: time.Now,
				Wait: func(context.Context, time.Duration) error { return errors.New("unexpected retry") },
			}, SupervisorDependencies{
				Source: src, Hook: &idleHook{}, Input: newTestInput(false), Effects: noopEffects{}, Authorizer: acceptingAuthorizer{},
				RunSession: func(context.Context, Config, Dependencies) (Result, error) {
					return Result{FinalState: control.StateLocal}, cause
				},
			})
			if !errors.Is(err, cause) || src.nextCalls != 1 || src.closeCalls != 1 {
				t.Fatalf("active=%v cause=%v result=%v calls=%d closes=%d", active, cause, err, src.nextCalls, src.closeCalls)
			}
		}
	}
}

func TestRetryPacesAccessDenialButKeepsTransientBudget(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	src := &scriptedSource{outcomes: []sourceOutcome{{err: syscall.EACCES}, {err: errors.Join(transport.ErrPeerAuthentication, context.DeadlineExceeded)}, {err: syscall.ECONNREFUSED}}}
	var delays []time.Duration
	err := RunSupervisor(ctx, SupervisorConfig{Session: Config{QueueCapacity: 1, Now: time.Now}, Backoff: DefaultBackoffPolicy(), Now: time.Now,
		Wait: func(ctx context.Context, d time.Duration) error {
			delays = append(delays, d)
			if len(delays) == 3 {
				cancel()
			}
			return ctx.Err()
		}}, SupervisorDependencies{
		Source: src, Hook: &idleHook{}, Input: newTestInput(false), Effects: noopEffects{}, Authorizer: acceptingAuthorizer{}, RunSession: RunSession})
	if !errors.Is(err, context.Canceled) || len(delays) != 3 || delays[0] != 30*time.Second || delays[1] != 500*time.Millisecond || delays[2] != time.Second {
		t.Fatalf("delays %v, err %v", delays, err)
	}
}

func TestRetryLinkAndAuthenticationPacing(t *testing.T) {
	down := true
	c := SupervisorConfig{Backoff: DefaultBackoffPolicy(), LinkDown: func() bool { return down }, Random: func() float64 { return 0 }}
	c.Backoff.Jitter = true
	for _, tc := range []struct {
		down bool
		code string
		want time.Duration
	}{
		{true, "network_failed", 24 * time.Second},
		{false, "tls_identity_mismatch", 24 * time.Second},
		{false, "tls_timeout", 200 * time.Millisecond},
		{false, "network_reset", 200 * time.Millisecond},
	} {
		down = tc.down
		delay, err := c.retryDelay(1, FailureDescriptor{Code: tc.code})
		if err != nil || delay != tc.want {
			t.Fatalf("down=%v code=%s delay=%v err=%v", tc.down, tc.code, delay, err)
		}
	}
}

func TestRetryBriefSessionsKeepBudgetUntilStable(t *testing.T) {
	now := time.Unix(100, 0)
	policy := DefaultBackoffPolicy()
	src := &scriptedSource{}
	for range 4 {
		src.outcomes = append(src.outcomes, sourceOutcome{connection: &stubConnection{}})
	}
	var delays []time.Duration
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := RunSupervisor(ctx, SupervisorConfig{
		Session: Config{QueueCapacity: 1, Now: func() time.Time { return now }},
		Backoff: policy, Now: func() time.Time { return now },
		Wait: func(_ context.Context, d time.Duration) error {
			delays = append(delays, d)
			if len(delays) == 4 {
				cancel()
			}
			return nil
		},
	}, SupervisorDependencies{
		Source: src, Hook: &idleHook{}, Input: newTestInput(false), Effects: noopEffects{}, Authorizer: acceptingAuthorizer{},
		RunSession: func(context.Context, Config, Dependencies) (Result, error) {
			if src.nextCalls == 4 {
				now = now.Add(policy.StableAfter)
			} else {
				now = now.Add(time.Second)
			}
			return Result{FinalState: control.StateLocal}, errors.New("lost")
		},
	})
	if !errors.Is(err, context.Canceled) || src.nextCalls != 4 || len(delays) != 4 {
		t.Fatalf("calls=%d delays=%v err=%v", src.nextCalls, delays, err)
	}
	for i, want := range []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second, 250 * time.Millisecond} {
		if delays[i] != want {
			t.Fatalf("reset at wrong time: %v", delays)
		}
	}
}

func TestRecentRetryRespectsSlowAndSessionBudgets(t *testing.T) {
	now := time.Now()
	c := SupervisorConfig{Backoff: DefaultBackoffPolicy(), Now: func() time.Time { return now }, RecentRetry: func(time.Time) time.Duration { return 750 * time.Millisecond }, recentUntil: now.Add(30 * time.Second)}
	check := func(code string, want time.Duration) {
		t.Helper()
		delay, err := c.acquisitionDelay(5, FailureDescriptor{Code: code})
		if err != nil || delay != want {
			t.Fatal(code, delay, err)
		}
	}
	check("network_refused", 750*time.Millisecond)
	check("tls_identity_mismatch", 30*time.Second)
	if d, err := c.retryDelay(5, FailureDescriptor{}); err != nil || d != 4*time.Second {
		t.Fatal(d, err)
	}
	c.LinkDown = func() bool { return true }
	check("network_refused", 30*time.Second)
	c.LinkDown = nil
	now = c.recentUntil
	check("network_refused", 4*time.Second)
}
