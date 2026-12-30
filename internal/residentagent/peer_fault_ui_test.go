package residentagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestSavedResumeSignalsRetryOnlyForSelectedPeer(t *testing.T) {
	o, p := reconnectFixture(t)
	o.sessionState = "CONNECTING"
	o.peerAlias, o.sessionFingerprint = p.Alias, p.Fingerprint
	o.sessionDone = make(chan struct{})
	defer func() { o.sessionDone = nil }()
	o.sessionOutcome = &sessionOutcome{savedResume: true}
	state, id := o.peerInputObservation(p.Fingerprint)
	if state != peerupdate.InputReconnecting || id == "" || o.peerInputState("other") != "" {
		t.Fatal(state, id)
	}
	o.workspaceInput = sessionWorkspaceInput{waiting: true, peer: p.Fingerprint}
	if o.peerInputState(p.Fingerprint) != peerupdate.InputWaitingPermission {
		t.Fatal("prompt suppressed")
	}
	o.workspaceInput = sessionWorkspaceInput{}
	o.sessionOutcome.savedResume = false
	if o.peerInputState(p.Fingerprint) != "" {
		t.Fatal("first connection advertised recovery")
	}
}

func TestFaultUIRequiresCurrentSavedConsentAndContinuousRetry(t *testing.T) {
	o, p := reconnectFixture(t)
	now := time.Now()
	signal := peerupdate.RetrySignal{Since: now.Add(-6 * time.Second), Seen: now}
	peers := map[string]peerupdate.RetrySignal{p.Fingerprint: signal}
	check := func(want bool) {
		t.Helper()
		if got := o.faultTarget(now, peers); (got == p) != want {
			t.Fatalf("target %v expected eligible=%v", got, want)
		}
	}
	check(false)
	o.sessionFaulted = true
	check(false)
	o.recoverablePeer = p
	check(true)
	peers[p.Fingerprint] = peerupdate.RetrySignal{Since: now.Add(-5 * time.Second), Seen: now}
	check(false)
	peers[p.Fingerprint] = peerupdate.RetrySignal{Since: now.Add(-15 * time.Second), Seen: now.Add(-7 * time.Second)}
	check(false)
	peers[p.Fingerprint] = signal
	for _, flag := range []*bool{&o.manualStop, &o.updateApplying, &o.desktopChanging, &o.maintenancePaused, &o.switchHold} {
		*flag = true
		check(false)
		*flag = false
	}
	o.automaticUIStarted.Store(true)
	check(false)
	o.automaticUIStarted.Store(false)
	trust := o.trust.(*stubTrustStore)
	trust.document.Peers[0].AllowInboundControl = false
	check(false)
	trust.document.Peers[0].AllowInboundControl = true
	check(true)
	if err := appsettings.SaveResume(o.localAppData, appsettings.Resume{ManualStop: true}); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestFaultUIRechecksStopAfterVerification(t *testing.T) {
	o, p := reconnectFixture(t)
	o.sessionFaulted, o.recoverablePeer = true, p
	now := time.Now()
	peers := map[string]peerupdate.RetrySignal{p.Fingerprint: {Seen: now, Since: now.Add(-8 * time.Second)}}
	signals := func(time.Time) map[string]peerupdate.RetrySignal { return peers }
	verified := false
	verify := func(ctx context.Context, start func(string) error) error {
		verified = true
		if err := appsettings.PauseRecovery(o.localAppData, true); err != nil {
			t.Fatal(err)
		}
		if err := appsettings.PauseRecovery(o.localAppData, false); err != nil {
			t.Fatal(err)
		}
		err := start("")
		if !errors.Is(err, peerupdate.ErrDenied) {
			t.Fatal(err)
		}
		return err
	}
	if !o.recoverFaultUI(context.Background(), now, peers, signals, verify) || !verified {
		t.Fatal("missing verification")
	}
}
