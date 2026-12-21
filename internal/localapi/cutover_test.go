package localapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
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
