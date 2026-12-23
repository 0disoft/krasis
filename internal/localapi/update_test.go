package localapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestUpdateRouteRequiresLocalAuthenticationBeforeDispatch(t *testing.T) {
	h := &handler{token: strings.Repeat("a", 64)}
	r := httptest.NewRequest(http.MethodPost, "/v1/update", strings.NewReader(`{"schema":"krasis.peer-update/v1","action":"ALLOW"}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d", w.Code)
	}
}

func TestUpdateInspectionIsBoundedAndLegacyResponsesStayCompatible(t *testing.T) {
	peer := strings.Repeat("a", 64)
	if !(UpdateRequest{Schema: UpdateSchema, Action: "INSPECT", Peer: peer}).Valid() {
		t.Fatal("inspection rejected")
	}
	for _, r := range []UpdateRequest{{Schema: UpdateSchema, Action: "INSPECT"}, {Schema: UpdateSchema, Action: "INSPECT", Peer: peer, Directory: "private"}, {Schema: UpdateSchema, Action: "INSPECT", Peer: peer, ID: strings.Repeat("a", 32)}} {
		if r.Valid() {
			t.Fatal("cross-action fields accepted")
		}
	}
	raw, _ := json.Marshal(UpdateResult{Schema: UpdateSchema, Code: "ok"})
	if strings.Contains(string(raw), "peerInfo") {
		t.Fatal("legacy strict decoders would reject response")
	}
}

func TestUpdateRequestRejectsUnknownActionsAndCrossActionFields(t *testing.T) {
	peer := strings.Repeat("a", 64)
	for _, r := range []UpdateRequest{
		{Schema: UpdateSchema, Action: "STATUS", Peer: peer},
		{Schema: UpdateSchema, Action: "BACKGROUND_STATUS", Peer: peer},
		{Schema: UpdateSchema, Action: "ALLOW", Peer: peer, Directory: "C:/other"},
		{Schema: UpdateSchema, Action: "SEND", Peer: peer, Directory: "bad\x00path"},
		{Schema: UpdateSchema, Action: "APPLY", Peer: peer, ID: "../escape"},
		{Schema: UpdateSchema, Action: "EXEC", Peer: peer},
	} {
		if r.Valid() {
			t.Fatalf("accepted: %+v", r)
		}
	}
	if !(UpdateRequest{Schema: UpdateSchema, Action: "ALLOW", Peer: peer}).Valid() {
		t.Fatal("valid permission rejected")
	}
}

type rolloutStub struct{ *stubOperations }

func (rolloutStub) Update(context.Context, UpdateRequest) (UpdateResult, error) {
	v := peerupdate.WorkspaceRuntime{Ring: "TEST", Mode: "IDLE"}
	return UpdateResult{Code: "peer_status", Schema: UpdateSchema, LocalWorkspace: v, PeerWorkspace: v}, nil
}
func TestWorkspaceRuntimeHeader(t *testing.T) {
	h := handler{token: strings.Repeat("a", 64), operations: rolloutStub{&stubOperations{}}}
	for _, action := range []string{"INSPECT", "INSPECT_PROGRESS"} {
		for _, header := range []string{"", "1"} {
			r := httptest.NewRequest("POST", "/v1/update", strings.NewReader(`{"schema":"`+UpdateSchema+`","action":"`+action+`","peer":"`+strings.Repeat("b", 64)+`"}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+h.token)
			r.Header.Set("X-Krasis-Workspace", header)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			for _, field := range []string{"localWorkspace", "peerWorkspace"} {
				if w.Code != 200 || strings.Contains(w.Body.String(), field) != (header == "1" && action == "INSPECT_PROGRESS") {
					t.Fatal(w.Code, w.Body.String())
				}
			}
		}
	}
}
