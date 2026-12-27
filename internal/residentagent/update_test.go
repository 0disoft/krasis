package residentagent

import (
	"context"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/truststore"
	"strings"
	"testing"
	"time"
)

func TestManagementAuthorizationIndependentOfInputState(t *testing.T) {
	trust := &stubTrustStore{document: truststore.Document{Peers: []truststore.PeerRecord{{Alias: "B", Fingerprint: "paired"}}}}
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := &Operations{root: root, trust: trust}
	for _, state := range []string{"LOCAL", "CONNECTED", "RECONNECTING", "FAULTED"} {
		o.sessionState = state
		o.sessionFaulted = state == "FAULTED"
		if !o.updateAuthorized(root, "B", "paired") {
			t.Fatalf("management blocked in %s", state)
		}
	}
	if o.updateAuthorized(root, "other", "unknown") {
		t.Fatal("unpaired peer authorized")
	}
	o.updateApplying = true
	if o.updateAuthorized(root, "B", "paired") {
		t.Fatal("apply fence ignored")
	}
	o.updateApplying = false
	now := time.Now()
	trust.document.Peers[0].RevokedAt = &now
	if o.updateAuthorized(root, "B", "paired") {
		t.Fatal("revocation ignored")
	}
	trust.document.Peers[0].RevokedAt = nil
	cancel()
	if o.updateAuthorized(root, "B", "paired") {
		t.Fatal("shutdown ignored")
	}
}

func TestUpdateProgressTrustedInspectionOnly(t *testing.T) {
	peer := strings.Repeat("a", 64)
	trust := &stubTrustStore{document: truststore.Document{Peers: []truststore.PeerRecord{{Alias: "B", Fingerprint: peer}}}}
	o := &Operations{root: t.Context(), trust: trust, updates: &peerupdate.Manager{}}
	report := peerupdate.DesktopUpdate{App: 623, Phase: "APPROVAL", Channel: "APT"}
	if v, err := o.Update(t.Context(), localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "REPORT_DESKTOP", Desktop: &report}); err != nil || v.Code != "ok" {
		t.Fatalf("report %s %v", v.Code, err)
	}
	for _, action := range []string{"INSPECT_CHANNEL", "INSPECT_PROGRESS"} {
		r := localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: action, Peer: peer}
		v, err := o.Update(t.Context(), r)
		if err != nil || v.Code != "peer_status" || (v.LocalDesktop != nil) != (action == "INSPECT_PROGRESS") || v.PeerDesktop != nil {
			t.Fatalf("%s %+v %v", action, v, err)
		}
		r.Peer = strings.Repeat("b", 64)
		if v, _ := o.Update(t.Context(), r); v.Code != "rejected" || v.LocalDesktop != nil {
			t.Fatal("untrusted inspection")
		}
	}
}

func TestUpdateRecoveryRequiresConnectedSession(t *testing.T) {
	peer := strings.Repeat("a", 64)
	o := &Operations{updates: &peerupdate.Manager{}, sessionFingerprint: peer, sessionState: "CONNECTED"}
	r := localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "REPORT_RECOVERY", Peer: peer, ID: strings.Repeat("c", 32), Desktop: &peerupdate.DesktopUpdate{App: 686, Channel: "APT", Phase: "CURRENT"}}
	check := func(want bool) {
		t.Helper()
		v, err := o.Update(t.Context(), r)
		_, _, _, e := o.updates.InspectUpdateProgress(peer, time.Now())
		if err != nil || v.Code != "ok" || e.LocalReconnected != want {
			t.Fatal(v.Code, err, e)
		}
	}
	check(true)
	o.sessionFingerprint = strings.Repeat("b", 64)
	check(false)
	o.sessionFingerprint, o.sessionState = peer, "RECONNECTING"
	check(false)
}
