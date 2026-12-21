package localapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadinessContract(t *testing.T) {
	token := strings.Repeat("a", 64)
	h := handler{token: token, operations: &stubOperations{}}
	for _, c := range []struct {
		method, query, body string
		auth                bool
		want                int
	}{
		{"POST", "", "{}", false, 401},
		{"GET", "", "", true, 405},
		{"POST", "?peer=a", "{}", true, 400},
		{"POST", "", "{\"peer\":\"bad\"}", true, 400},
		{"POST", "", "{\"action\":\"stage\"}", true, 400},
		{"POST", "", "{}", true, 404},
	} {
		req := httptest.NewRequest(c.method, readinessPath+c.query, strings.NewReader(c.body))
		if c.auth {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != c.want {
			t.Fatal(c, w.Code)
		}
	}
}

type recoveryReadinessStub struct{ *stubOperations }

func (recoveryReadinessStub) Readiness(context.Context, string) WorkspaceReadiness {
	return WorkspaceReadiness{Recovery: "network", Missing: true}
}

func TestReadinessRecoveryNegotiation(t *testing.T) {
	token := strings.Repeat("a", 64)
	h := handler{token: token, operations: recoveryReadinessStub{&stubOperations{}}}
	for _, enabled := range []bool{false, true} {
		req := httptest.NewRequest("POST", readinessPath, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+token)
		if enabled {
			req.Header.Set("X-Krasis-Recovery", "1")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		for _, field := range []string{`"recovery":"network"`, `"missing":true`} {
			if w.Code != 200 || strings.Contains(w.Body.String(), field) != enabled {
				t.Fatal(w.Code, w.Body.String())
			}
		}
	}
}
