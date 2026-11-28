package residentagent

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/transport"
)

func TestProductAuthorizerChecksCurrentPolicyAndCreatesFreshLeases(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	node := newFlowNode(t, ctx)
	now := time.Now()
	identity, err := node.pairing.identities.OpenTransport(transport.AuthenticatedPeerConnector, now)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := transport.AuthenticatedPeerFromCertificate(identity.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	store := node.pairing.trust
	if _, err := store.ImportWithCertificate(peer, identity.Certificate[0], "peer", true, now); err != nil {
		t.Fatal(err)
	}
	policy, err := store.NewPeerPolicyMonitor(peer, now)
	if err != nil {
		t.Fatal(err)
	}
	authorizer := productAuthorizer{policy}
	var profiles []handoff.Summary
	session := handoff.WithSession(ctx, handoff.New(func(s handoff.Summary) { profiles = append(profiles, s) }))
	firstAttempt := handoff.Begin(session, "receiver", "session", "epoch", now)
	first, accepted, err := authorizer.AuthorizeLease(firstAttempt, peer, "session", "epoch", now)
	if err != nil || !accepted || len(first) != 32 {
		t.Fatal("first lease", accepted, err)
	}
	handoff.Finish(firstAttempt, "ok")
	if len(profiles) != 1 || profiles[0].TrustRead == nil || !profiles[0].Valid() {
		t.Fatal("missing or invalid inbound profile", profiles)
	}
	for _, step := range []string{"prelock", "lock", "store_read", "certificate", "certificate_match"} {
		if _, ok := (*profiles[0].TrustRead)[step]; !ok {
			t.Errorf("missing observed step %q", step)
		}
	}
	if runtime.GOOS == "windows" {
		read := *profiles[0].TrustRead
		var children uint32
		for _, step := range []string{"reparse", "open_info", "owner", "acl_query", "acl_check", "close"} {
			micros, ok := read["prelock_parent_"+step]
			if !ok {
				t.Errorf("missing parent directory timing %q", step)
			}
			children += micros
		}
		if _, ok := read["prelock_parent_info"]; ok {
			t.Fatal("parent directory metadata was checked twice", read)
		}
		if children > read["prelock_parent_acl"] {
			t.Fatal("parent directory timings exceed the enclosing span", read)
		}
	}
	second, accepted, err := authorizer.AuthorizeLease(ctx, peer, "session", "epoch", now)
	if err != nil || !accepted || first == second {
		t.Fatal("lease identifier was reused", accepted, err)
	}
	if _, err := store.Update(peer.CertificateSHA256, "peer", false, now); err != nil {
		t.Fatal(err)
	}
	denied := handoff.Begin(session, "receiver", "session", "next", now)
	if lease, accepted, err := authorizer.AuthorizeLease(denied, peer, "session", "next", now); err != nil || accepted || lease != "" {
		t.Fatal("withdrawn grant accepted", accepted, err)
	}
	handoff.Finish(denied, "error")
	if len(profiles) != 2 || profiles[1].TrustRead == nil {
		t.Fatal("missing trace for the independently checked denied request", profiles)
	}
	cancel()
	if _, _, err := (productAuthorizer{}).AuthorizeLease(ctx, peer, "session", "epoch", now); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled request reached trust reader", err)
	}
}
