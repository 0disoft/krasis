package localapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func TestClientAuthenticatesAndValidatesSchemas(t *testing.T) {
	control := filepath.Join(protectedRoot(t), "control")
	server, err := Listen(control, &stubOperations{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx) }()
	client, err := OpenClient(control)
	if err != nil {
		t.Fatal(err)
	}
	status, err := client.Status(context.Background())
	if err != nil || status.State != "LOCAL" {
		t.Fatalf("Status() = %+v, %v", status, err)
	}
	trust, err := client.Trust(context.Background())
	if err != nil || trust.Peers == nil {
		t.Fatalf("Trust() = %+v, %v", trust, err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestClientRejectsIncompatibleResponseSchema(t *testing.T) {
	client := &Client{
		credentials: ClientCredentials{Endpoint: Endpoint{Address: "127.0.0.1:1234"}, Token: strings.Repeat("a", 64)},
		http: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"schemaVersion":"krasis.agent.status/v2","state":"LOCAL","actions":[],"deviceFingerprint":"","identityGeneration":0}`)),
			}, nil
		})},
	}
	if _, err := client.Status(context.Background()); !errors.Is(err, ErrProtocol) {
		t.Fatalf("Status() error = %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func TestClientClassifiesUnavailableAndAuthenticationFailures(t *testing.T) {
	if _, err := OpenClient(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("OpenClient() error = %v", err)
	}
	client := &Client{
		credentials: ClientCredentials{Endpoint: Endpoint{Address: "127.0.0.1:1"}, Token: "invalid"},
		http:        http.DefaultClient,
	}
	if _, err := client.Status(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Status() error = %v", err)
	}
}

func TestWorkspaceFeaturesNegotiateWithoutChangingLegacyCalls(t *testing.T) {
	for _, mode := range []string{"legacy", "current", "denied"} {
		t.Run(mode, func(t *testing.T) {
			var queries []string
			client := &Client{
				credentials: ClientCredentials{Endpoint: Endpoint{Address: "127.0.0.1:1234"}, Token: strings.Repeat("a", 64)},
				http: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					queries = append(queries, req.URL.RawQuery)
					extra, status := "", http.StatusOK
					switch {
					case mode == "denied":
						status = http.StatusUnauthorized
					case req.URL.RawQuery == "workspaceInput=1":
						extra = `,"workspaceInput":{"peers":{"paired":{"platform":"ubuntu"}}}`
					case req.URL.RawQuery == "workspaceInput=2" && mode == "current":
						extra = `,"workspaceInput":{"peers":{"paired":{"platform":"ubuntu","features":{"layout":"HORIZONTAL","clipboardReady":false}}}}`
					}
					body := `{"schemaVersion":"` + StatusSchemaVersion + `","state":"LOCAL","actions":[]` + extra + `}`
					return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				})},
			}
			v, err := client.WorkspaceStatusV2(context.Background())
			if mode == "denied" {
				if !errors.Is(err, ErrAuthentication) || len(queries) != 1 {
					t.Fatal("authentication failure triggered fallback", err, queries)
				}
				return
			}
			if err != nil || v.WorkspaceInput == nil || v.WorkspaceInput.Peers["paired"].Platform != "ubuntu" {
				t.Fatal(v, err)
			}
			want := "workspaceInput=2"
			if mode == "legacy" {
				want += " workspaceInput=1"
			}
			if strings.Join(queries, " ") != want || (v.WorkspaceInput.Peers["paired"].Features != nil) != (mode == "current") {
				t.Fatal(v.WorkspaceInput, queries)
			}
		})
	}
}

func TestLatestWorkspaceStatusKeepsLegacyFallbackOrder(t *testing.T) {
	for _, terminalStatus := range []int{http.StatusOK, http.StatusUnauthorized} {
		t.Run(http.StatusText(terminalStatus), func(t *testing.T) {
			var queries []string
			client := &Client{
				credentials: ClientCredentials{Endpoint: Endpoint{Address: "127.0.0.1:1234"}, Token: strings.Repeat("a", 64)},
				http: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					queries = append(queries, req.URL.RawQuery)
					extra, status := "", http.StatusOK
					if req.URL.RawQuery == "workspaceInput=2" {
						status = terminalStatus
						extra = `,"workspaceInput":{"peers":{}}`
					}
					body := `{"schemaVersion":"` + StatusSchemaVersion + `","state":"LOCAL","actions":[]` + extra + `}`
					return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				})},
			}
			v, err := ReadWorkspaceStatus(t.Context(), client)
			if got := strings.Join(queries, " "); got != "workspaceInput=8 workspaceInput=7 workspaceInput=6 workspaceInput=5 workspaceInput=4 workspaceInput=3 workspaceInput=2" {
				t.Fatalf("workspace queries: %s", got)
			}
			if terminalStatus == http.StatusUnauthorized {
				if !errors.Is(err, ErrAuthentication) {
					t.Fatal(err)
				}
			} else if err != nil || v.WorkspaceInput == nil {
				t.Fatal(v, err)
			}
		})
	}
}
