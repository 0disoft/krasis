package localapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/peerupdate"
)

type clipboardAccessStub struct {
	Operations
	got []string
}

func (s *clipboardAccessStub) DesktopClipboard(_ context.Context, peer string) ClipboardAccessStatus {
	s.got = append(s.got, peer)
	return ClipboardAccessStatus{Code: "ok", TextOnly: true, Scope: "session", Peer: peer, Access: peerupdate.ClipboardRecovering,
		Observation: &peerupdate.ClipboardTransferObservation{ElapsedMillis: 42}}
}

func TestClipboardAccessRouteRequiresAuthenticationAndExactRetryTarget(t *testing.T) {
	stub := &clipboardAccessStub{}
	token, peer := strings.Repeat("a", 64), strings.Repeat("b", 64)
	h := &handler{token: token, operations: stub}
	for _, tc := range []struct {
		name, method, body, token string
		status                    int
	}{
		{"unauthenticated", http.MethodPost, `{"peer":"` + peer + `"}`, "", http.StatusUnauthorized},
		{"bad peer", http.MethodPost, `{"peer":"bad"}`, token, http.StatusBadRequest},
		{"extra field", http.MethodPost, `{"peer":"` + peer + `","access":"READY"}`, token, http.StatusBadRequest},
		{"status", http.MethodGet, "", token, http.StatusOK},
		{"retry", http.MethodPost, `{"peer":"` + peer + `"}`, token, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, clipboardAccessPath, strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer "+tc.token)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
		})
	}
	if len(stub.got) != 2 || stub.got[0] != "" || stub.got[1] != peer {
		t.Fatalf("unexpected operation calls: %v", stub.got)
	}
}

func TestClipboardObservationIsAnOptInRead(t *testing.T) {
	token := strings.Repeat("a", 64)
	stub := &clipboardAccessStub{}
	h := &handler{token: token, operations: stub}
	for _, tc := range []struct {
		path, method, token string
		status              int
		observation         bool
	}{
		{clipboardAccessPath, http.MethodGet, token, http.StatusOK, false},
		{clipboardObservationPath, http.MethodGet, token, http.StatusOK, true},
		{clipboardObservationPath, http.MethodGet, "", http.StatusUnauthorized, false},
		{clipboardObservationPath, http.MethodPost, token, http.StatusMethodNotAllowed, false},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if found := strings.Contains(w.Body.String(), `"observation":{"elapsedMillis":42,"stateAgeMillis":0}`); found != tc.observation || w.Code != tc.status {
			t.Fatalf("%s %s: status %d, body %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
	if len(stub.got) != 2 {
		t.Fatalf("unexpected operation calls: %v", stub.got)
	}
}

func TestDesktopClipboardStatusFallsBackToLegacyOnNotFound(t *testing.T) {
	var paths []string
	client := &Client{
		credentials: ClientCredentials{Endpoint: Endpoint{Address: "127.0.0.1:1234"}, Token: strings.Repeat("a", 64)},
		http: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			paths = append(paths, req.URL.Path)
			status := http.StatusOK
			if req.URL.Path == clipboardObservationPath {
				status = http.StatusNotFound
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"code":"ok","peer":"","transfer":{"state":""}}`))}, nil
		})},
	}
	got, err := client.DesktopClipboardStatus(context.Background())
	if err != nil || got.Code != "ok" || got.Observation != nil || !slices.Equal(paths, []string{clipboardObservationPath, clipboardAccessPath}) {
		t.Fatalf("status %+v, error %v, paths %v", got, err, paths)
	}
}

func TestClipboardPolicyDoesNotChangeStrictOlderSchemas(t *testing.T) {
	token := strings.Repeat("a", 64)
	h := &handler{token: token, operations: &clipboardAccessStub{}}
	for _, path := range []string{clipboardAccessPath, clipboardObservationPath, clipboardPolicyPath} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), `"scope":"session"`) != (path == clipboardPolicyPath) || w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"textOnly":true`) != (path == clipboardPolicyPath) {
			t.Fatal(path, w.Code, w.Body)
		}
	}
}
