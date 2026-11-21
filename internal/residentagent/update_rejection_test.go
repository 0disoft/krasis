package residentagent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/truststore"
)

func TestUpdateStatusProjectionPreservesV1JSON(t *testing.T) {
	for _, tc := range []struct {
		status peerupdate.Status
		want   string
	}{
		{peerupdate.Status{}, `{"clipboardTransfer":{"state":""},"state":"","allowed":null}`},
		{peerupdate.Status{State: "IDLE", Allowed: []string{}}, `{"clipboardTransfer":{"state":""},"state":"IDLE","allowed":[]}`},
		{
			peerupdate.Status{
				ClipboardTransfer: peerupdate.ClipboardTransfer{
					State: "FAILED", Format: "files", Direction: "RECEIVE", Code: "expired", Bytes: 1, Total: 2,
				},
				ClipboardPeer: "clip", Diagnostic: "SENT", ReceivedDiagnostic: "saved",
				PeerGeneration: 3, PeerRevision: "remote", Bytes: 4, Total: 5,
				State: "APPLYING", Allowed: []string{"trusted"}, ID: "claim", Revision: "staged", Generation: 6, Peer: "target",
			},
			`{"clipboardTransfer":{"state":"FAILED","format":"files","direction":"RECEIVE","code":"expired","bytes":1,"total":2},"clipboardPeer":"clip","diagnostic":"SENT","receivedDiagnostic":"saved","peerGeneration":3,"peerRevision":"remote","bytes":4,"total":5,"state":"APPLYING","allowed":["trusted"],"id":"claim","revision":"staged","generation":6,"peer":"target"}`,
		},
	} {
		wire, err := json.Marshal(projectUpdateStatus(tc.status))
		if err != nil || string(wire) != tc.want {
			t.Fatalf("update status JSON = %s, %v, want %s", wire, err, tc.want)
		}
	}
}

func TestUpdateApplyRejectionsExposeFixedReason(t *testing.T) {
	for _, reason := range []string{"preflight_failed", "busy", "session_changed", "claim_failed"} {
		t.Run(reason, func(t *testing.T) {
			fp := strings.Repeat("b", 64)
			o := testOperationsWithTrust(t, &stubTrustStore{document: truststore.Document{Peers: []truststore.PeerRecord{{Fingerprint: fp, Alias: "B"}}}})
			o.updates = &peerupdate.Manager{}
			if reason != "preflight_failed" {
				o.preflight = func(string) error { return nil }
			}
			if reason == "busy" {
				o.updateApplying = true
			}
			if reason == "session_changed" {
				o.sessionDone = make(chan struct{})
				o.peerAlias = "other"
			}
			r, err := o.Update(context.Background(), localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "APPLY", Peer: fp, ID: strings.Repeat("c", 32)})
			if err != nil || r.Code != "apply_"+reason || o.counters["peer_update_apply_"+reason] != 1 || r.Directory != "" {
				t.Fatalf("rejection missing or exposed a launch: %+v %v", r, err)
			}
			if reason == "busy" && !o.updateApplying {
				t.Fatal("busy request released another claim")
			}
		})
	}
}
