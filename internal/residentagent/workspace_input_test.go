package residentagent

import (
	"context"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/truststore"
	"github.com/0disoft/krasis/internal/wininput"
)

func TestWorkspaceInputFollowsPortalAndCurrentPeerAuthority(t *testing.T) {
	store := &stubTrustStore{document: truststore.Document{Peers: []truststore.PeerRecord{
		{Fingerprint: "paired", AllowInboundControl: true}, {Fingerprint: "other", AllowInboundControl: true},
	}}}
	o, err := New(context.Background(), productidentity.PublicIdentity{Fingerprint: "self", Generation: 1}, nil, nil, store)
	if err != nil {
		t.Fatal(err)
	}
	defer o.stopAgent(nil)
	o.sessionDone, o.sessionState = make(chan struct{}), "CONNECTING"
	observer := &sessionObserver{operations: o, done: o.sessionDone}
	oldObserver := &sessionObserver{operations: o, done: make(chan struct{})}
	check := func(want string) {
		t.Helper()
		status, err := o.WorkspaceStatus(context.Background())
		if err != nil || status.WorkspaceInput == nil || status.WorkspaceInput.State != want || o.peerInputState("paired") != want || o.peerInputState("other") != "" {
			t.Fatalf("workspace = %+v, peer state = %q, error = %v, want %q", status.WorkspaceInput, o.peerInputState("paired"), err, want)
		}
		v5, err := o.WorkspaceStatusV5(t.Context())
		wantConnected := status.State == "CONNECTED" && want != ""
		if err != nil || v5.WorkspaceInput.Peers["paired"].InputConnected != wantConnected ||
			v5.WorkspaceInput.Peers["other"].InputConnected || status.WorkspaceInput.Peers["paired"].InputConnected {
			t.Fatalf("connection indicator mismatched its peer or affected legacy status: %+v, %v", v5.WorkspaceInput, err)
		}
		legacy, err := o.Status(context.Background())
		if err != nil || legacy.WorkspaceInput != nil {
			t.Fatalf("legacy status exposed workspace input: %+v, %v", legacy, err)
		}
	}
	oldObserver.ObserveInputPermission("paired", true)
	check("")
	observer.ObserveInputPermission("paired", true)
	check(peerupdate.InputWaitingPermission)
	observer.ObserveInputPermission("paired", false)
	check("")
	observer.ObserveInputCapabilities("paired", false)
	observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
	check(peerupdate.InputSendOnly)
	o.sessionState = "CONNECTING"
	observer.ObserveInputCapabilities("paired", true)
	observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
	check(peerupdate.InputSendReceive)
	store.document.Peers[0].AllowInboundControl = false
	check(peerupdate.InputSendOnly)
	now := time.Now()
	store.document.Peers[0].RevokedAt = &now
	check("")
}

func TestPermissionExpiryUsesOnlyTheResolvedAndStillTrustedPeer(t *testing.T) {
	now := time.Now()
	for _, check := range []struct {
		name, requested, reported, want string
		revoked, cancelled              bool
	}{
		{"exact resolved peer for alias-only request", "", "original", peerupdate.InputPermissionExpired, false, false},
		{"explicit fingerprint is authoritative", "original", "other", peerupdate.InputPermissionExpired, false, false},
		{"no guessed alias", "", "", "", false, false},
		{"revoked peer", "", "original", "", true, false},
		{"cancelled permission request", "", "original", "", false, true},
	} {
		t.Run(check.name, func(t *testing.T) {
			o := testOperations(t, nil)
			peers := []truststore.PeerRecord{{Alias: "B", Fingerprint: "original"}, {Alias: "C", Fingerprint: "other"}}
			if check.revoked {
				peers[0].RevokedAt = &now
			}
			o.trust = &stubTrustStore{document: truststore.Document{Peers: peers}}
			o.peerAlias, o.sessionFingerprint = "B", check.requested
			o.sessionDone, o.sessionState = make(chan struct{}), "CONNECTING"
			reporter := &sessionObserver{operations: o, done: o.sessionDone}
			if check.reported != "" {
				reporter.ObserveInputPermission(check.reported, true)
				reporter.ObserveInputPermission(check.reported, false)
			}
			o.finishSession(o.sessionDone, &sessionOutcome{}, wininput.ErrWaylandPermissionExpired, check.cancelled, false)
			if a, b := o.peerInputState("original"), o.peerInputState("other"); a != check.want || b != "" {
				t.Fatalf("original %q, unrelated %q, want %q and empty", a, b, check.want)
			}
		})
	}
}

func (o *Operations) peerInputState(peer string) string {
	state, _ := o.peerInputObservation(peer)
	return state
}

func TestWorkspaceCapturePhaseAndPressureExpiry(t *testing.T) {
	o, err := New(t.Context(), productidentity.PublicIdentity{Fingerprint: "self", Generation: 1}, nil, nil, &stubTrustStore{})
	if err != nil {
		t.Fatal(err)
	}
	defer o.stopAgent(nil)
	o.sessionDone, o.sessionState = make(chan struct{}), "CONNECTED"
	p := &heartbeatPressure{}
	o.heartbeatPressure.Store(p)
	check := func(version int, want string) {
		t.Helper()
		v, err := o.WorkspaceStatusFor(t.Context(), version)
		if err != nil || v.CapturePhase != want {
			t.Fatal(version, v.CapturePhase, err)
		}
	}
	now := time.Now()
	p.busy(now)
	check(7, "")
	p.slowInput(now.Add(-300 * time.Millisecond))
	p.slowInput(now)
	check(6, "")
	check(7, "DELAYED")
	p.recovering.Store(true)
	check(7, "INPUT_RECOVERY")
	o.sessionState = "RECONNECTING"
	check(7, "")
	if p.recentRetry(now) != 750*time.Millisecond || p.recentRetry(now.Add(1900*time.Millisecond)) != 100*time.Millisecond {
		t.Fatal("pressure deadline ignored")
	}
	p.recovering.Store(false)
	if p.phase(now.Add(2*time.Second)) != "" {
		t.Fatal("stale delay")
	}
}

func TestWorkspaceIdentityTracksSessionAndExpiredPromptOnly(t *testing.T) {
	o, err := New(t.Context(), productidentity.PublicIdentity{Fingerprint: "self", Generation: 1}, nil, nil, &stubTrustStore{})
	if err != nil {
		t.Fatal(err)
	}
	defer o.stopAgent(nil)
	o.sessionDone, o.sessionState, o.peerAlias, o.sessionFingerprint = make(chan struct{}), "RECONNECTING", "B", "session"
	check := func(version int, want string) {
		t.Helper()
		v, err := o.WorkspaceStatusFor(t.Context(), version)
		if err != nil || v.ActiveFingerprint != want {
			t.Fatal(version, v, err)
		}
	}
	check(7, "")
	check(8, "session")
	o.sessionFingerprint = ""
	o.workspaceInput.peer = "runner"
	check(8, "runner")
	o.sessionDone = nil
	o.sessionState = ""
	check(8, "")
	o.lastStopReason = "input_permission_expired"
	check(8, "runner")
}
