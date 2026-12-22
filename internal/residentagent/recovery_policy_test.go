package residentagent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/wininput"
)

func TestRecoveryIntentRejectsStaleRequests(t *testing.T) {
	for _, mode := range []string{"different alias", "different pin", "changed during preflight", "removed during preflight", "paused"} {
		t.Run(mode, func(t *testing.T) {
			o, s := reconnectFixture(t)
			req := localapi.OperationRequest{PeerAlias: s.Alias, Fingerprint: s.Fingerprint, AutomaticResume: true}
			change := func() {
				if err := appsettings.SaveResume(o.localAppData, s); err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "different alias":
				s.Alias = "other"
				change()
			case "different pin":
				s.Fingerprint = strings.Repeat("c", 64)
				req.Fingerprint = ""
				change()
			case "changed during preflight":
				o.preflight = func(string) error {
					s = appsettings.Resume{ManualStop: true}
					change()
					return nil
				}
			case "removed during preflight":
				o.preflight = func(string) error {
					s = appsettings.Resume{}
					change()
					return nil
				}
			case "paused":
				if err := appsettings.PauseRecovery(o.localAppData, true); err != nil {
					t.Fatal(err)
				}
			}
			result, err := o.Connect(t.Context(), req)
			if err != nil || result.Status != "REJECTED" {
				t.Fatalf("obsolete request started: %+v %v", result, err)
			}
			if got, err := appsettings.LoadResume(o.localAppData); err != nil || got != s {
				t.Fatalf("intent overwritten: %+v %v", got, err)
			}
		})
	}
}

func TestRecoverySingleOwner(t *testing.T) {
	o, s := reconnectFixture(t)
	results := make(chan string, 8)
	for range cap(results) {
		go func() {
			r, _ := o.Connect(t.Context(), localapi.OperationRequest{PeerAlias: s.Alias, AutomaticResume: true})
			results <- r.Code
		}()
	}
	counts := map[string]int{}
	for range cap(results) {
		counts[<-results]++
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if counts["connect_started"] != 1 || counts["already_active"] != 7 || o.sessionFingerprint != s.Fingerprint {
		t.Fatalf("owners %v pinned=%t", counts, o.sessionFingerprint == s.Fingerprint)
	}
}

func TestRecoveryRetiresPriorAttempt(t *testing.T) {
	var old *sessionObserver
	finished := errors.New("finished")
	o := testOperations(t, func(_ context.Context, _ string, obs agent.SupervisorObserver) error {
		if old == nil {
			old = obs.(*sessionObserver)
			return wininput.ErrProtectedInput
		}
		obs.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
		old.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorBackoff})
		old.observeLink("network_link_down")
		old.observeListener("address_listener_bind_failed")
		old.ObserveInputBackend(true)
		old.setNetworkRetry(func() {})
		return finished
	})
	o.sessionDone = make(chan struct{})
	o.sessionOutcome = &sessionOutcome{}
	err := o.runWithProtectedRecovery(t.Context(), "peer", &sessionObserver{operations: o, done: o.sessionDone}, func() bool { return false }, func(context.Context, time.Duration) error { return nil })
	if err != finished || o.sessionState != "CONNECTED" || o.linkDown || o.listenerStage != "" || o.inputBackend == "PROTECTED" || o.sessionOutcome.retryNetwork != nil {
		t.Fatalf("stale callback: %s %v", o.sessionState, err)
	}
}

func TestRecoveryHistoryTracksLatestFailureAcrossReconnect(t *testing.T) {
	o := testOperations(t, nil)
	o.sessionDone = make(chan struct{})
	observer := &sessionObserver{operations: o, done: o.sessionDone}
	observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
	observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorBackoff, FailureKind: "acquire"})
	observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorBackoff, FailureKind: "session", FailureComponent: "liveness", FailurePhase: "heartbeat", FailureCode: "peer_timeout"})
	observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
	o.sessionDone = make(chan struct{})
	observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorBackoff, FailureKind: "acquire"})
	d, err := o.Diagnostics(t.Context())
	if err != nil || d.Counters["last_connected_unix_ms"] == 0 || d.Counters["last_failure_unix_ms"] == 0 || d.Counters["last_failure_reconnect_heartbeat_timeout"] != 1 || d.Counters["last_failure_reconnect_acquire_failed"] != 0 || d.Counters["reconnect_acquire_failed"] != 1 {
		t.Fatalf("wrong history: %+v %v", d, err)
	}
}
