package residentagent

import (
	"context"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/truststore"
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
