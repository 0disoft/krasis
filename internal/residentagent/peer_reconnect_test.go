package residentagent

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/truststore"
)

func reconnectFixture(t *testing.T) (*Operations, appsettings.Resume) {
	t.Helper()
	saved := appsettings.Resume{Alias: "peer", Fingerprint: strings.Repeat("b", 64)}
	o := testOperations(t, func(ctx context.Context, alias string, observer agent.SupervisorObserver) error {
		if alias != saved.Alias || !observer.(*sessionObserver).automaticResume {
			t.Error("wrong resume target or mode")
		}
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
		<-ctx.Done()
		return context.Cause(ctx)
	})
	o.localAppData = t.TempDir()
	o.trust = &stubTrustStore{document: truststore.Document{Peers: []truststore.PeerRecord{{Alias: saved.Alias, Fingerprint: saved.Fingerprint, AllowInboundControl: true}}}}
	if err := appsettings.SaveResume(o.localAppData, saved); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := o.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return o, saved
}

func TestRetrySignalOnlyForSelectedPeer(t *testing.T) {
	o, s := reconnectFixture(t)
	o.sessionState = "RECONNECTING"
	o.sessionDone = make(chan struct{})
	defer func() { o.sessionDone = nil }()
	o.sessionFingerprint, o.peerAlias = s.Fingerprint, s.Alias
	if o.peerInputState(s.Fingerprint) != peerupdate.InputReconnecting || o.peerInputState("other") != "" {
		t.Fatal("wrong peer scope")
	}
	o.workspaceInput = sessionWorkspaceInput{peer: s.Fingerprint, waiting: true}
	if o.peerInputState(s.Fingerprint) != peerupdate.InputWaitingPermission {
		t.Fatal("masked permission prompt")
	}
	o.workspaceInput = sessionWorkspaceInput{}
	o.sessionState = "CONNECTING"
	if o.peerInputState(s.Fingerprint) != "" {
		t.Fatal("initial connection advertised a retry")
	}
}

func TestJoinOnlyPersistentPeerRetry(t *testing.T) {
	o, s := reconnectFixture(t)
	var w peerRetryWindow
	now := time.Now()
	observe := func(at, seen int) {
		w.observe(t.Context(), o, now.Add(time.Duration(at)*time.Second), map[string]peerupdate.RetrySignal{s.Fingerprint: {Seen: now.Add(time.Duration(seen) * time.Second)}})
	}
	observe(0, 0)
	observe(5, 0)
	observe(5, 4)
	if o.sessionDone != nil {
		t.Fatal("acted on one sample or a brief interruption")
	}
	w.observe(t.Context(), o, now.Add(6*time.Second), nil)
	observe(7, 7)
	if o.sessionDone != nil {
		t.Fatal("lost evidence did not reset window")
	}
	observe(12, 12)
	if o.sessionDone == nil {
		t.Fatal("did not join waiting peer")
	}
	for _, at := range []int{15, 21, 27} {
		observe(at, at)
	}
	o.mu.Lock()
	starts, fp := o.counters["connect_started"], o.sessionFingerprint
	o.mu.Unlock()
	if starts != 1 || fp != s.Fingerprint {
		t.Fatal("duplicate or wrong target", starts)
	}
	if got, err := appsettings.LoadResume(o.localAppData); err != nil || got != s {
		t.Fatal("saved pairing changed", err)
	}
}

func TestPeerRetryHonorsLocalDecisions(t *testing.T) {
	for _, mode := range []string{"disconnect", "saved stop", "pause", "revoked", "inbound off", "changed target", "upgrade", "maintenance", "permission expired", "switch", "fault"} {
		t.Run(mode, func(t *testing.T) {
			o, s := reconnectFixture(t)
			now := time.Now()
			var w peerRetryWindow
			w.observe(t.Context(), o, now, map[string]peerupdate.RetrySignal{s.Fingerprint: {Seen: now}})
			p := &o.trust.(*stubTrustStore).document.Peers[0]
			switch mode {
			case "disconnect":
				o.Disconnect(t.Context(), localapi.OperationRequest{})
			case "saved stop":
				if err := appsettings.SaveResume(o.localAppData, appsettings.Resume{ManualStop: true}); err != nil {
					t.Fatal(err)
				}
			case "pause":
				if err := appsettings.PauseRecovery(o.localAppData, true); err != nil {
					t.Fatal(err)
				}
			case "revoked":
				p.RevokedAt = &now
			case "inbound off":
				p.AllowInboundControl = false
			case "changed target":
				if err := appsettings.SaveResume(o.localAppData, appsettings.Resume{Alias: "other", Fingerprint: strings.Repeat("c", 64)}); err != nil {
					t.Fatal(err)
				}
			case "upgrade":
				o.updateApplying = true
			case "maintenance":
				o.maintenancePaused = true
			case "permission expired":
				o.lastStopReason = localapi.StopReasonInputPermissionExpired
			case "switch":
				o.switchHold = true
			case "fault":
				o.sessionFaulted = true
			}
			for _, d := range []time.Duration{6, 12, 18, 24} {
				at := now.Add(d * time.Second)
				w.observe(t.Context(), o, at, map[string]peerupdate.RetrySignal{s.Fingerprint: {Seen: at}})
			}
			if o.sessionDone != nil {
				t.Fatal("unexpected resume")
			}
		})
	}
}

func TestPeerRetryRechecksStateAfterPreflight(t *testing.T) {
	o, s := reconnectFixture(t)
	o.updates = &peerupdate.Manager{}
	now := time.Now()
	var w peerRetryWindow
	calls := 0
	o.preflight = func(string) error { calls++; return nil }
	for i := 0; i < 20; i++ {
		at := now.Add(time.Duration(i) * 3 * time.Second)
		w.observe(t.Context(), o, at, map[string]peerupdate.RetrySignal{s.Fingerprint: {Seen: at}})
	}
	if o.sessionDone != nil || calls != 3 {
		t.Fatal("stale resume or unbounded checks", calls)
	}
}

func TestPeerRetryFreshEpisodeRearmsExhaustedWindow(t *testing.T) {
	o, s := reconnectFixture(t)
	var w peerRetryWindow
	start := time.Now()
	calls := 0
	o.preflight = func(string) error { calls++; return context.DeadlineExceeded }
	observe := func(second, episode int) {
		now := start.Add(time.Duration(second) * time.Second)
		w.observe(t.Context(), o, now, map[string]peerupdate.RetrySignal{s.Fingerprint: {Seen: now, Since: start.Add(time.Duration(episode) * time.Second)}})
	}
	for i := 0; i <= 36; i += 3 {
		observe(i, 0)
	}
	if calls != 3 {
		t.Fatal("same session exceeded budget", calls)
	}
	observe(39, 39)
	observe(42, 39)
	if calls != 3 {
		t.Fatal("new session skipped settling period")
	}
	observe(45, 39)
	if calls != 4 || w.attempts != 1 {
		t.Fatal("restart did not refresh budget", calls, w.attempts)
	}
}

func TestPeerRetryIDRotatesOnlyAfterActive(t *testing.T) {
	o, s := reconnectFixture(t)
	done := make(chan struct{})
	o.sessionDone, o.sessionOutcome = done, &sessionOutcome{}
	defer func() { o.sessionDone = nil; o.sessionOutcome = nil }()
	o.peerAlias, o.sessionFingerprint = s.Alias, s.Fingerprint
	observer := sessionObserver{operations: o, done: done}
	backoff := func() string {
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorBackoff})
		_, id := o.peerInputObservation(s.Fingerprint)
		return id
	}
	first := backoff()
	if len(first) != 32 || backoff() != first {
		t.Fatal("unstable episode")
	}
	if _, id := o.peerInputObservation("other"); id != "" {
		t.Fatal("shared retry ID with unrelated peer")
	}
	observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
	if _, id := o.peerInputObservation(s.Fingerprint); id != "" {
		t.Fatal("active session advertised retry")
	}
	if id := backoff(); id == "" || id == first {
		t.Fatal("new failure reused old episode")
	}
}

func TestUpdateHandoffRequiresFreshMatchingRetryEvidence(t *testing.T) {
	for _, mode := range []string{"matching", "other", "manual stop", "revoked", "new episode", "duplicate", "no episode", "no hint"} {
		t.Run(mode, func(t *testing.T) {
			o, s := reconnectFixture(t)
			var w peerRetryWindow
			start := time.Now()
			hint := s.Fingerprint
			if mode == "other" {
				hint = strings.Repeat("c", 64)
			}
			if mode == "no hint" {
				hint = ""
			}
			signal := peerupdate.RetrySignal{Seen: start, Since: start}
			if mode == "no episode" {
				signal.Since = time.Time{}
			}
			observe := func(now time.Time) {
				w.observeHandoff(t.Context(), o, now, map[string]peerupdate.RetrySignal{s.Fingerprint: signal}, hint)
			}
			observe(start)
			if o.sessionDone != nil {
				t.Fatal("one observation started input")
			}
			at := start.Add(2 * time.Second)
			if mode != "duplicate" {
				signal.Seen = at
			}
			switch mode {
			case "new episode":
				signal.Since = at
			case "manual stop":
				o.manualStop = true
			case "revoked":
				o.trust.(*stubTrustStore).document.Peers[0].RevokedAt = &at
			}
			observe(at)
			if (o.sessionDone != nil) != (mode == "matching") {
				t.Fatal("unexpected handoff decision", mode)
			}
		})
	}
}

func TestUpdateHandoffPollingDoesNotWaitForThirdThreeSecondTick(t *testing.T) {
	for _, handoff := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			o, s := reconnectFixture(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			hint := ""
			if handoff {
				hint = s.Fingerprint
			}
			start := time.Now()
			// The management channel publishes one sample every two seconds.
			go o.pollPeerReconnect(ctx, hint, func(now time.Time) map[string]peerupdate.RetrySignal {
				seen := start.Add(now.Sub(start).Truncate(2 * time.Second))
				return map[string]peerupdate.RetrySignal{s.Fingerprint: {Seen: seen, Since: start}}
			})
			for _, at := range []time.Duration{time.Second, 2 * time.Second, 9 * time.Second} {
				time.Sleep(start.Add(at).Sub(time.Now()))
				synctest.Wait()
				o.mu.Lock()
				count := o.counters["connect_started"]
				o.mu.Unlock()
				want := 0
				if handoff && at >= 2*time.Second || at == 9*time.Second {
					want = 1
				}
				if int(count) != want {
					t.Fatalf("handoff=%t time=%v starts=%d want=%d", handoff, at, count, want)
				}
			}
		})
	}
}
