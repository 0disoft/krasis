package localapi

import (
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
