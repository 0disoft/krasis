package localapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestDesktopReportCannotAuthorizeOtherOperations(t *testing.T) {
	report := peerupdate.DesktopUpdate{App: 623, Channel: "MANUAL", Phase: "IDLE"}
	r := UpdateRequest{Schema: UpdateSchema, Action: "REPORT_DESKTOP", Desktop: &report}
	if !r.Valid() {
		t.Fatal("report rejected")
	}
	r.Peer = strings.Repeat("a", 64)
	if r.Valid() {
		t.Fatal("per-peer report accepted")
	}
	for _, action := range []string{"ALLOW", "DENY", "INSPECT", "INSPECT_CHANNEL", "INSPECT_PROGRESS"} {
		r.Action = action
		if r.Valid() {
			t.Fatal(action)
		}
	}
	r.Desktop = nil
	if !r.Valid() {
		t.Fatal("inspection rejected")
	}
	body, err := json.Marshal(UpdateResult{})
	if err != nil || strings.Contains(string(body), "Desktop") || strings.Contains(string(body), "hold") {
		t.Fatal(string(body), err)
	}
}
