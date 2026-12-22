//go:build linux || windows

package residentagent

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/truststore"
)

func TestReadinessJournal(t *testing.T) {
	ctx := t.Context()
	src, dst := handoffNodes(t, ctx)
	a, b := src[0], dst[0]
	client := deviceFileTestClient(t, a.flowNode)
	check := func(want string) {
		t.Helper()
		s, err := client.Readiness(ctx, a.run.Review.Peer)
		if err != nil || s.Saved != want || s.Link != "LOCAL" {
			t.Fatal(want, s, err)
		}
		data, _ := json.Marshal(s)
		for _, private := range []string{a.run.Review.Peer, a.run.Operation, a.run.Review.Plan, a.operations.localAppData, "upper"} {
			if strings.Contains(string(data), private) {
				t.Fatal("private metadata")
			}
		}
	}
	check("staged")
	runPair(t, ctx, a, b, "clean")
	check("committed")
	runPair(t, ctx, a, b, "drop")
	check("release")
	if !pairState(t, a).Outstanding {
		t.Fatal("inspection cleared the reservation")
	}
}

func TestReadinessDecisions(t *testing.T) {
	s := appsettings.PairState{}
	if savedDecision(s, false) != "prepared" {
		t.Fatal("prepare")
	}
	s.Committed = true
	for _, phase := range []string{appsettings.SelectionPrepared, appsettings.SelectionCommit, appsettings.SelectionAbort} {
		s.Selection = &appsettings.SelectionRecord{Phase: phase}
		if savedDecision(s, false) != "selection" {
			t.Fatal(phase)
		}
	}
	s.Selection = nil
	s.Outstanding = true
	if savedDecision(s, true) != "reserved" || savedDecision(s, false) != "release" {
		t.Fatal("release")
	}
}

func TestReadinessSelectedPeer(t *testing.T) {
	store := &stubTrustStore{document: truststore.Document{Peers: []truststore.PeerRecord{{Fingerprint: "a", AllowInboundControl: true}, {Fingerprint: "b"}}}}
	o := testOperations(t, nil)
	o.trust = store
	o.localAppData = t.TempDir()
	o.sessionDone = make(chan struct{})
	o.sessionState = "CONNECTED"
	o.sessionFingerprint = "a"
	o.workspaceInput = sessionWorkspaceInput{peer: "a", prepared: true, canReceive: true}
	check := func(id, link, input string) {
		t.Helper()
		s := o.Readiness(t.Context(), id)
		if s.Saved != "none" || s.Link != link || s.LocalInput != input || s.Online {
			t.Fatal(s)
		}
	}
	check("a", "CONNECTED", peerupdate.InputSendReceive)
	check("b", "LOCAL", "")
	store.document.Peers[0].AllowInboundControl = false
	check("a", "CONNECTED", peerupdate.InputSendOnly)
	o.sessionState = "CONNECTING"
	o.workspaceInput = sessionWorkspaceInput{peer: "a", waiting: true}
	check("a", "CONNECTING", peerupdate.InputWaitingPermission)
	o.sessionDone = nil
	o.lastStopReason = localapi.StopReasonInputPermissionExpired
	check("a", "LOCAL", peerupdate.InputPermissionExpired)
	now := time.Now()
	store.document.Peers[0].RevokedAt = &now
	check("a", "UNKNOWN", "")
}

func TestReadinessRevalidatesLayoutAndInputAfterReconnect(t *testing.T) {
	o, s := reconnectFixture(t)
	o.sessionDone = make(chan struct{})
	o.sessionOutcome = &sessionOutcome{}
	o.sessionFingerprint = s.Fingerprint
	defer func() { o.sessionDone = nil; o.sessionOutcome = nil }()
	observer := &sessionObserver{operations: o, done: o.sessionDone}
	o.sessionState = "RECONNECTING"
	observer.ObserveInputCapabilities(s.Fingerprint, true)
	observer.prepareFeatures(s.Fingerprint, "RIGHT")
	if v := o.Readiness(t.Context(), s.Fingerprint); v.Edge != "" || v.LocalInput != "" {
		t.Fatal(v)
	}
	o.sessionState = "CONNECTED"
	if v := o.Readiness(t.Context(), s.Fingerprint); v.Edge != "RIGHT" || v.LocalInput != peerupdate.InputSendReceive {
		t.Fatal(v)
	}
	o.sessionState = "RECONNECTING"
	o.trust.(*stubTrustStore).document.Peers[0].AllowInboundControl = false
	observer.ObserveInputCapabilities(s.Fingerprint, true)
	observer.prepareFeatures(s.Fingerprint, "LEFT")
	observer.retired = true
	observer.prepareFeatures(s.Fingerprint, "TOP")
	o.sessionState = "CONNECTED"
	if v := o.Readiness(t.Context(), s.Fingerprint); v.Edge != "LEFT" || v.LocalInput != peerupdate.InputSendOnly {
		t.Fatal(v)
	}
}
