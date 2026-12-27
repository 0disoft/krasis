package localapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestServerAuthenticatesAndDispatchesBoundedOperations(t *testing.T) {
	control := filepath.Join(protectedRoot(t), "control")
	operations := &stubOperations{}
	server, err := Listen(control, operations)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx) }()
	credentials, err := LoadClientCredentials(control)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: time.Second}
	unauthorized, err := client.Get("http://" + credentials.Endpoint.Address + "/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", unauthorized.StatusCode)
	}
	_ = unauthorized.Body.Close()

	status := request(t, client, credentials, http.MethodGet, "/v1/status", "")
	if status.StatusCode != http.StatusOK || !strings.Contains(readBody(t, status), `"state":"LOCAL"`) {
		t.Fatalf("status = %d", status.StatusCode)
	}
	body := `{"schemaVersion":"krasis.agent.operation/v1","peerAlias":"peer"}`
	connected := request(t, client, credentials, http.MethodPost, "/v1/connect", body)
	if connected.StatusCode != http.StatusOK || !strings.Contains(readBody(t, connected), `"code":"completed"`) {
		t.Fatalf("connect status = %d", connected.StatusCode)
	}
	operations.mu.Lock()
	connectCalls := operations.connectCalls
	operations.mu.Unlock()
	if connectCalls != 1 {
		t.Fatalf("connect calls = %d", connectCalls)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestServerRejectsUnknownTrailingAndOversizedRequestsBeforeDispatch(t *testing.T) {
	control := filepath.Join(protectedRoot(t), "control")
	operations := &stubOperations{}
	server, err := Listen(control, operations)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx) }()
	credentials, err := LoadClientCredentials(control)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: time.Second}
	for _, body := range []string{
		`{"schemaVersion":"krasis.agent.operation/v1","unknown":true}`,
		`{"schemaVersion":"krasis.agent.operation/v1"} {}`,
		`{"schemaVersion":"krasis.agent.operation/v1","peerAlias":"peer\nforged"}`,
		`{"schemaVersion":"krasis.agent.operation/v1","peerAlias":"` + strings.Repeat("x", maxRequestBytes) + `"}`,
	} {
		response := request(t, client, credentials, http.MethodPost, "/v1/connect", body)
		if response.StatusCode != http.StatusBadRequest {
			t.Fatalf("status = %d for body length %d", response.StatusCode, len(body))
		}
		_ = response.Body.Close()
	}
	operations.mu.Lock()
	calls := operations.connectCalls
	operations.mu.Unlock()
	if calls != 0 {
		t.Fatalf("connect calls = %d", calls)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

type stubOperations struct {
	mu           sync.Mutex
	connectCalls int
}

type workspaceStatusOperations struct{ stubOperations }

func (*workspaceStatusOperations) WorkspaceStatus(context.Context) (Status, error) {
	return Status{SchemaVersion: StatusSchemaVersion, State: "CONNECTING", WorkspaceInput: &WorkspaceInput{State: "WAITING_PERMISSION"}}, nil
}

func (o *workspaceStatusOperations) WorkspaceStatusV2(ctx context.Context) (Status, error) {
	value, err := o.WorkspaceStatus(ctx)
	value.WorkspaceInput.Peers = map[string]WorkspacePeerInput{"paired": {
		Platform: "ubuntu", Features: &WorkspacePeerFeatures{Layout: "HORIZONTAL", ReleaseUpdates: "APT"},
	}}
	return value, err
}

func (o *workspaceStatusOperations) WorkspaceStatusV3(ctx context.Context) (Status, error) {
	value, err := o.WorkspaceStatusV2(ctx)
	peer := value.WorkspaceInput.Peers["paired"]
	peer.Features.VerticalLayout, peer.Features.Placement = true, "TOP"
	return value, err
}

func (o *workspaceStatusOperations) WorkspaceStatusV4(ctx context.Context) (Status, error) {
	value, err := o.WorkspaceStatusV3(ctx)
	peer := value.WorkspaceInput.Peers["paired"]
	peer.Features.OverlapAvailable, peer.Features.EdgeProfile = true, "TOP:20:80:10:75"
	return value, err
}

func (o *workspaceStatusOperations) WorkspaceStatusV5(ctx context.Context) (Status, error) {
	value, err := o.WorkspaceStatusV4(ctx)
	peer := value.WorkspaceInput.Peers["paired"]
	peer.Online, peer.InputConnected, peer.LastSeenMillis = true, true, 123
	value.WorkspaceInput.Peers["paired"] = peer
	return value, err
}

func (o *workspaceStatusOperations) WorkspaceStatusV8(ctx context.Context) (Status, error) {
	v, err := o.WorkspaceStatusV7(ctx)
	v.ActiveFingerprint = strings.Repeat("a", 64)
	return v, err
}

func (o *workspaceStatusOperations) WorkspaceStatusV7(ctx context.Context) (Status, error) {
	v, err := o.WorkspaceStatusV6(ctx)
	v.CapturePhase = "DELAYED"
	return v, err
}

func (o *workspaceStatusOperations) WorkspaceStatusV6(ctx context.Context) (Status, error) {
	value, err := o.WorkspaceStatusV5(ctx)
	value.InputSwitch = &InputSwitchStatus{Target: strings.Repeat("a", 64), Phase: SwitchConnecting}
	return value, err
}

func TestWorkspaceStatusIsAuthenticatedAndOptIn(t *testing.T) {
	token := strings.Repeat("a", 64)
	h := &handler{token: token, operations: &workspaceStatusOperations{}}
	for _, tc := range []struct {
		path, token                                                   string
		status                                                        int
		workspace, features, placement, overlap, devices, inputSwitch bool
	}{
		{"/v1/status", token, http.StatusOK, false, false, false, false, false, false},
		{"/v1/status?workspaceInput=1", token, http.StatusOK, true, false, false, false, false, false},
		{"/v1/status?workspaceInput=2", token, http.StatusOK, true, true, false, false, false, false},
		{"/v1/status?workspaceInput=3", token, http.StatusOK, true, true, true, false, false, false},
		{"/v1/status?workspaceInput=4", token, http.StatusOK, true, true, true, true, false, false},
		{"/v1/status?workspaceInput=5", token, http.StatusOK, true, true, true, true, true, false},
		{"/v1/status?workspaceInput=6", token, http.StatusOK, true, true, true, true, true, true},
		{"/v1/status?workspaceInput=6", strings.Repeat("b", 64), http.StatusUnauthorized, false, false, false, false, false, false},
		{"/v1/status?workspaceInput=5", strings.Repeat("b", 64), http.StatusUnauthorized, false, false, false, false, false, false},
		{"/v1/status?workspaceInput=4", strings.Repeat("b", 64), http.StatusUnauthorized, false, false, false, false, false, false},
		{"/v1/status?workspaceInput=3", strings.Repeat("b", 64), http.StatusUnauthorized, false, false, false, false, false, false},
		{"/v1/status?workspaceInput=2&extra=1", token, http.StatusOK, false, false, false, false, false, false},
		{"/v1/status?workspaceInput=1", strings.Repeat("b", 64), http.StatusUnauthorized, false, false, false, false, false, false},
		{"/v1/status?workspaceInput=2", strings.Repeat("b", 64), http.StatusUnauthorized, false, false, false, false, false, false},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		body := res.Body.String()
		if res.Code != tc.status || strings.Contains(body, `"workspaceInput"`) != tc.workspace || strings.Contains(body, `"features"`) != tc.features || strings.Contains(body, `"placement"`) != tc.placement || strings.Contains(body, `"edgeProfile"`) != tc.overlap || strings.Contains(body, `"lastSeenMillis"`) != tc.devices || strings.Contains(body, `"inputConnected"`) != tc.devices || strings.Contains(body, `"inputSwitch"`) != tc.inputSwitch {
			t.Fatalf("%s: status %d, body %s", tc.path, res.Code, body)
		}
	}
}

func (*stubOperations) Status(context.Context) (Status, error) {
	return Status{SchemaVersion: StatusSchemaVersion, State: "LOCAL", Actions: []string{}}, nil
}
func (operations *stubOperations) Connect(context.Context, OperationRequest) (OperationResult, error) {
	operations.mu.Lock()
	operations.connectCalls++
	operations.mu.Unlock()
	return completedResult(), nil
}
func (*stubOperations) Disconnect(context.Context, OperationRequest) (OperationResult, error) {
	return completedResult(), nil
}
func (*stubOperations) Pair(context.Context, OperationRequest) (OperationResult, error) {
	return completedResult(), nil
}
func (*stubOperations) Diagnostics(context.Context) (Diagnostics, error) {
	return Diagnostics{SchemaVersion: DiagnosticsSchemaVersion, State: "LOCAL", Counters: map[string]uint64{}}, nil
}
func (*stubOperations) Trust(context.Context) (Trust, error) {
	return Trust{SchemaVersion: TrustSchemaVersion, Peers: []TrustedPeer{}}, nil
}
func (*stubOperations) RevokeTrust(context.Context, OperationRequest) (OperationResult, error) {
	return completedResult(), nil
}
func (*stubOperations) Topology(context.Context) (Topology, error) {
	return Topology{SchemaVersion: TopologySchemaVersion, State: "LOCAL", Layout: "UNCONFIGURED", Peers: []TopologyPeer{}}, nil
}
func (*stubOperations) SafeStop(context.Context) (OperationResult, error) {
	return completedResult(), nil
}

func completedResult() OperationResult {
	return OperationResult{SchemaVersion: ResultSchemaVersion, Status: "COMPLETED", Code: "completed"}
}

func request(t *testing.T, client *http.Client, credentials ClientCredentials, method, path, body string) *http.Response {
	t.Helper()
	request, err := http.NewRequest(method, "http://"+credentials.Endpoint.Address+path, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+credentials.Token)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func readBody(t *testing.T, response *http.Response) string {
	t.Helper()
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("response is not JSON: %s", data)
	}
	return string(data)
}
