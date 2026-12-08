package localapi

import (
	"context"
	"net/http"
	"net/http/httptest"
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
	return ClipboardAccessStatus{Code: "ok", Peer: peer, Access: peerupdate.ClipboardRecovering}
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
