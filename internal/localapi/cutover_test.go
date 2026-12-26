package localapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

type cutoverBackend struct {
	stubOperations
	called bool
}

func (b *cutoverBackend) Cutover(context.Context, CutoverRequest) CutoverResult {
	b.called = true
	return CutoverResult{Code: "unexpected"}
}

func TestCutoverRequestBoundary(t *testing.T) {
	token := strings.Repeat("a", 64)
	backend := &cutoverBackend{}
	for _, tc := range []struct {
		method, query, body    string
		authenticated, preview bool
		code                   int
	}{
		{"POST", "", "{}", false, true, 401},
		{"POST", "", "{}", true, false, 404},
		{"GET", "", "", true, true, 405},
		{"POST", "?activate=true", "{}", true, true, 400},
		{"POST", "", "{}", true, true, 400},
		{"POST", "", "{\"intent\":\"activate\",\"address\":\"localhost\"}", true, true, 400},
	} {
		h := handler{token: token, operations: &stubOperations{}}
		if tc.preview {
			h.operations = backend
		}
		req := httptest.NewRequest(tc.method, cutoverPath+tc.query, strings.NewReader(tc.body))
		if tc.authenticated {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.code || backend.called {
			t.Fatal(tc, w.Code)
		}
	}
}

func TestInputV4Route(t *testing.T) {
	id := func(v string) string { return v1.SeedID("route-test", v) }
	q := CutoverRequest{Intent: "session-v4", Operation: id("pair"), Stage: 1, Revision: 1, Port: 45000, MotionPort: 45002,
		Group:  &v2.Command{ID: id("command"), Group: id("group"), Expected: 1, Revision: 1},
		Review: v1.PairReview{LocalDisplay: id("a"), RemoteDisplay: id("b"), Plan: strings.Repeat("a", 64), Peer: strings.Repeat("b", 64)}}
	candidate := q
	candidate.PauseMotion = true
	if candidate.Valid() {
		t.Fatal("motion pause requires motion replacement")
	}
	candidate.ReplaceMotion = true
	if !candidate.Valid() {
		t.Fatal("valid motion pause request")
	}
	candidate = q
	candidate.MotionAddress = "192.168.1.8"
	if candidate.Valid() {
		t.Fatal("alternate address without motion replacement")
	}
	candidate.ReplaceMotion = true
	if !candidate.Valid() {
		t.Fatal("valid alternate address rejected")
	}
	for _, ip := range []string{"example.org", "0.0.0.0", "8.8.8.8", "::1", "192.168.1.2:45002"} {
		candidate.MotionAddress = ip
		if candidate.Valid() {
			t.Fatal("unapproved address", ip)
		}
	}
	for _, tc := range []struct {
		path, intent string
		auth         bool
		code         int
	}{
		{inputCutoverPath, "session-v4", false, 401},
		{inputCutoverPath, "session-v4", true, 200},
		{cutoverPath, "session-v4", true, 400},
		{inputCutoverPath, "session", true, 400},
		{cutoverPath, "session", true, 200},
	} {
		q.Intent = tc.intent
		if tc.intent == "session" {
			q.MotionPort = 0
		}
		if !q.Valid() {
			t.Fatal(tc)
		}
		data, e := json.Marshal(q)
		if e != nil {
			t.Fatal(e)
		}
		backend := &cutoverBackend{}
		h := handler{token: strings.Repeat("b", 64), operations: backend}
		req := httptest.NewRequest("POST", tc.path, bytes.NewReader(data))
		if tc.auth {
			req.Header.Set("Authorization", "Bearer "+h.token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.code || backend.called != (tc.code == 200) {
			t.Fatal(tc, w.Code)
		}
	}
}
