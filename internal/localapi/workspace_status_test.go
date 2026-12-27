package localapi

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestWorkspaceProjectionContract(t *testing.T) {
	token := strings.Repeat("a", 64)
	for version := 0; version <= 9; version++ {
		p, ok := WorkspaceProjectionFor(version)
		if version == 0 || version == 9 {
			if ok {
				t.Fatal("unexpected version", version)
			}
			continue
		}
		if !ok || p.Features != (version >= 2) || p.Placement != (version >= 3) || p.Overlap != (version >= 4) || p.Presence != (version >= 5) || p.InputSwitch != (version >= 6) || p.CapturePhase != (version >= 7) || p.ActiveFingerprint != (version >= 8) {
			t.Fatal(version, p)
		}
		query := strconv.Itoa(version)
		req := httptest.NewRequest(http.MethodGet, "/v1/status?workspaceInput="+query, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		for _, supported := range []bool{true, false} {
			h := &handler{token: token, operations: &stubOperations{}}
			want := "0"
			if supported {
				h.operations = &workspaceStatusOperations{}
				want = query
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if strings.Contains(w.Body.String(), `"activeFingerprint"`) != (supported && version >= 8) {
				t.Fatal(version, supported, w.Body.String())
			}
			if w.Code != http.StatusOK || w.Header().Get(workspaceStatusHeader) != want {
				t.Fatal(version, supported, w.Code, w.Header())
			}
		}
	}
}

func TestWorkspaceAcknowledgmentControlsFallback(t *testing.T) {
	for _, tc := range []struct {
		name, ack string
		calls     int
		want      error
	}{
		{"metadata unavailable", "8", 1, nil},
		{"explicitly unsupported", "0", 2, nil},
		{"mismatched reply", "3", 1, ErrProtocol},
		{"transport error", "", 1, ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := &Client{credentials: ClientCredentials{Endpoint: Endpoint{Address: "127.0.0.1:1234"}, Token: strings.Repeat("a", 64)},
				http: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					calls++
					if calls > tc.calls || req.URL.Query().Get("workspaceInput") != strconv.Itoa(9-calls) {
						t.Fatal("unexpected downgrade", req.URL)
					}
					if tc.ack == "" {
						return nil, io.ErrUnexpectedEOF
					}
					ack := tc.ack
					if calls == 2 {
						ack = "7"
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}, workspaceStatusHeader: {ack}}, Body: io.NopCloser(strings.NewReader(`{"schemaVersion":"` + StatusSchemaVersion + `","state":"LOCAL","actions":[]}`))}, nil
				})}}
			_, err := ReadWorkspaceStatus(t.Context(), c)
			if !errors.Is(err, tc.want) || calls != tc.calls {
				t.Fatal(err, calls)
			}
		})
	}
}
