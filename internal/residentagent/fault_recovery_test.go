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
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/truststore"
	"github.com/0disoft/krasis/internal/wininput"
)

func TestFaultRecoveryRequiresExactPreviouslyConnectedSession(t *testing.T) {
	for _, tc := range []struct {
		name              string
		connected, manual bool
		failure           error
		want              uint64
	}{
		{"hook", true, false, errors.New("capture stopped"), 1},
		{"never active", false, false, errors.New("start failed"), 0},
		{"manual", true, true, errors.New("cleanup failed"), 0},
		{"emergency", true, false, errors.Join(wininput.ErrEmergencyRelease, agent.ErrRecoveryUnverified), 0},
		{"revoked", true, false, agent.ErrSessionTrustRevoked, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := testOperations(t, nil)
			o.localAppData = t.TempDir()
			saved := appsettings.Resume{Alias: "peer", Fingerprint: strings.Repeat("a", 64)}
			if err := appsettings.SaveResume(o.localAppData, saved); err != nil {
				t.Fatal(err)
			}
			o.peerAlias, o.sessionFingerprint, o.manualStop, o.resumeState = saved.Alias, saved.Fingerprint, tc.manual, "SAVED"
			o.sessionDone = make(chan struct{})
			o.finishSession(o.sessionDone, &sessionOutcome{connected: tc.connected}, tc.failure, false, false)
			d, err := o.Diagnostics(t.Context())
			if err != nil || d.Counters["saved_fault_recoverable"] != tc.want {
				t.Fatalf("wrong eligibility %+v %v", d, err)
			}
			saved.Fingerprint = strings.Repeat("b", 64)
			if err := appsettings.SaveResume(o.localAppData, saved); err != nil {
				t.Fatal(err)
			}
			d, err = o.Diagnostics(t.Context())
			if err != nil || d.Counters["saved_fault_recoverable"] != 0 {
				t.Fatal("changed peer eligible")
			}
		})
	}
}

func TestNetworkWaitBelongsToCurrentReconnect(t *testing.T) {
	o := testOperations(t, nil)
	o.sessionDone = make(chan struct{})
	o.sessionState = "RECONNECTING"
	observer := sessionObserver{operations: o, done: o.sessionDone}
	check := func(want uint64) {
		t.Helper()
		d, err := o.Diagnostics(context.Background())
		if err != nil || d.Counters["local_link_down"] != want {
			t.Fatalf("diagnostics=%v error=%v", d, err)
		}
	}
	observer.observeLink("network_link_down")
	check(1)
	observer.observeLink("network_link_unknown")
	check(0)
	observer.observeLink("network_link_down")
	observer.observeLink("network_link_usable")
	check(0)
	o.sessionDone = make(chan struct{})
	observer.observeLink("network_link_down")
	check(0)
}

func TestFaultRecoveryEligibilityThroughLocalAPI(t *testing.T) {
	base := t.TempDir()
	paths, _, _, err := productidentity.BootstrapWindows(base, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	fp := strings.Repeat("b", 64)
	trust := &stubTrustStore{document: truststore.Document{Peers: []truststore.PeerRecord{{Alias: "peer", Fingerprint: fp}}}}
	o := testOperationsWithTrust(t, trust)
	o.localAppData = base
	o.runner = func(_ context.Context, _ string, observer agent.SupervisorObserver) error {
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
		return errors.New("capture stopped")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	server, err := localapi.Listen(paths.Control, o)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	c, err := localapi.OpenClient(paths.Control)
	if err != nil {
		t.Fatal(err)
	}
	start, err := c.Connect(localapi.WithPeerFingerprint(ctx, fp), "peer")
	if err != nil || start.Code != "connect_started" {
		t.Fatalf("start=%+v %v", start, err)
	}
	for {
		status, err := c.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == "FAULTED" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	check := func(want uint64) {
		t.Helper()
		d, err := c.Diagnostics(ctx)
		if err != nil || d.Counters["saved_fault_recoverable"] != want {
			t.Fatalf("diagnostics=%+v err=%v", d, err)
		}
	}
	check(1)
	if _, err := c.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	check(0)
}
