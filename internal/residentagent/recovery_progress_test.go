package residentagent

import (
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/truststore"
)

type retryStore struct {
	*stubTrustStore
	fp string
}

func (s retryStore) Connection(string) (truststore.ConnectionProfile, error) {
	return truststore.ConnectionProfile{Fingerprint: s.fp}, nil
}
func (s retryStore) SetConnection(string, truststore.ConnectionSettings) (truststore.ConnectionProfile, error) {
	panic("unexpected mutation")
}

func TestRecoveryProgressAndRetry(t *testing.T) {
	o, s := reconnectFixture(t)
	o.trust = retryStore{o.trust.(*stubTrustStore), s.Fingerprint}
	o.peerAlias, o.sessionFingerprint = s.Alias, s.Fingerprint
	o.sessionDone = make(chan struct{})
	wakes := 0
	o.sessionOutcome = &sessionOutcome{connected: true, retryNetwork: func() { wakes++ }}
	observer := &sessionObserver{operations: o, done: o.sessionDone}
	failed := agent.SupervisorSnapshot{State: agent.SupervisorBackoff, RetryAfter: time.Minute, FailureKind: "acquire", FailureComponent: "peer-acquire", FailureCode: "network_refused"}
	observer.ObserveSupervisor(failed)
	p := o.Readiness(t.Context(), s.Fingerprint).Progress
	if p == nil || !p.CanRetry || p.Next <= time.Now().UnixMilli() || p.Events[0].Reason != "reconnect_acquire_network_refused" {
		t.Fatal(p)
	}
	request := localapi.ConnectionRequest{SchemaVersion: localapi.ConnectionSchemaVersion, Action: "RETRY_NETWORK", PeerAlias: s.Alias, Fingerprint: s.Fingerprint}
	retry := func(r localapi.ConnectionRequest, want bool) {
		t.Helper()
		result, err := o.Connection(t.Context(), r)
		if err != nil || (result.Status == "COMPLETED") != want {
			t.Fatal(result, err)
		}
	}
	wrong := request
	wrong.Fingerprint = strings.Repeat("a", 64)
	retry(wrong, false)
	o.manualStop = true
	retry(request, false)
	o.manualStop = false
	retry(request, true)
	retry(request, false)
	if wakes != 1 {
		t.Fatal(wakes)
	}
	observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorAcquiring})
	observer.observeListener("address_discovery_started")
	if !o.progressLocked(s.Fingerprint).Searching {
		t.Fatal("not searching")
	}
	observer.ObserveSupervisor(failed)
	observer.observeListener("address_listener_rebound")
	if o.progressLocked(s.Fingerprint).Events[0].Updated {
		t.Fatal("rebind did not save an address")
	}
	observer.addressSaved()
	observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
	retry(request, false)
	p = o.progressLocked(s.Fingerprint)
	if !p.Restored || p.CanRetry || len(p.Events) != 1 || p.Events[0].Attempts != 2 || !p.Events[0].Updated || p.Events[0].Finished == 0 || p.Events[0].Initial {
		t.Fatal(p)
	}
	for range 6 {
		observer.ObserveSupervisor(failed)
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
	}
	if len(o.progressLocked(s.Fingerprint).Events) != 5 || o.progressLocked(wrong.Fingerprint) != nil {
		t.Fatal("history scope")
	}
}

func TestRecoveryStageIsLiveAndScopedToCurrentAttempt(t *testing.T) {
	o, s := reconnectFixture(t)
	o.peerAlias, o.sessionFingerprint = s.Alias, s.Fingerprint
	o.sessionDone = make(chan struct{})
	o.sessionOutcome = &sessionOutcome{connected: true}
	observer := &sessionObserver{operations: o, done: o.sessionDone}
	failure := agent.SupervisorSnapshot{State: agent.SupervisorBackoff, RetryAfter: time.Minute, FailureKind: "acquire", FailureComponent: "peer-acquire", FailureCode: "network_refused"}
	observer.ObserveSupervisor(failure)
	for _, stage := range []string{"address_authenticating", "address_auth_failed", "address_save_failed", "address_discovery_exhausted"} {
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorAcquiring})
		if reason := o.progressLocked(s.Fingerprint).Events[0].Reason; reason != "reconnect_acquire_network_refused" {
			t.Fatal("stale stage", reason)
		}
		observer.observeListener(stage)
		if got := o.progressLocked(s.Fingerprint); got.Searching || got.Events[0].Reason != stage {
			t.Fatal(stage, got)
		}
		observer.ObserveSupervisor(failure)
		if got := o.progressLocked(s.Fingerprint); got.Events[0].Reason == "address_authenticating" || got.Next == 0 {
			t.Fatal("stuck at authentication", got)
		}
	}
	observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
	if got := o.progressLocked(s.Fingerprint); got.Events[0].Reason != "reconnect_acquire_network_refused" {
		t.Fatal("history changed", got)
	}
}
