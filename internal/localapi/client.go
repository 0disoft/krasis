package localapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

const maxResponseBytes = 1 << 20

var (
	ErrUnavailable    = errors.New("resident agent is unavailable")
	ErrAuthentication = errors.New("local API authentication failed")
	ErrTransport      = errors.New("local API transport failed")
	ErrProtocol       = errors.New("local API protocol failed")
	ErrNotFound       = fmt.Errorf("%w: endpoint not found", ErrProtocol)
)

type Client struct {
	credentials ClientCredentials
	http        *http.Client
}

func OpenClient(controlDirectory string) (*Client, error) {
	credentials, err := LoadClientCredentials(controlDirectory)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, &requestError{ErrUnavailable, "endpoint credentials are absent", err}
		}
		return nil, &requestError{ErrAuthentication, "endpoint credentials are invalid", err}
	}
	return &Client{credentials: credentials, http: &http.Client{Timeout: clientRequestTimeout}}, nil
}

func (client *Client) Status(ctx context.Context) (Status, error) {
	return client.readStatus(ctx, "/v1/status")
}

func (client *Client) WorkspaceStatus(ctx context.Context) (Status, error) {
	return client.WorkspaceStatusFor(ctx, 1)
}

func (client *Client) WorkspaceStatusV2(ctx context.Context) (Status, error) {
	return client.WorkspaceStatusFor(ctx, 2)
}

// WorkspaceStatusV3 opts into live placement hints. Older agents keep their
// strict v2 response shape; an actual request failure is never downgraded.
func (client *Client) WorkspaceStatusV3(ctx context.Context) (Status, error) {
	return client.WorkspaceStatusFor(ctx, 3)
}

// WorkspaceStatusV4 independently opts into partial-edge hints.
func (client *Client) WorkspaceStatusV4(ctx context.Context) (Status, error) {
	return client.WorkspaceStatusFor(ctx, 4)
}

// WorkspaceStatusV5 opts into last-seen and input connection metadata.
func (client *Client) WorkspaceStatusV5(ctx context.Context) (Status, error) {
	return client.WorkspaceStatusFor(ctx, 5)
}

// WorkspaceStatusV6 opts into the current input switch and its outcome.
func (client *Client) WorkspaceStatusV6(ctx context.Context) (Status, error) {
	return client.WorkspaceStatusFor(ctx, 6)
}

func (client *Client) readStatus(ctx context.Context, path string) (Status, error) {
	var value Status
	err := client.get(ctx, path, &value)
	if err == nil && value.SchemaVersion != StatusSchemaVersion {
		err = ErrProtocol
	}
	return value, err
}

func (client *Client) Diagnostics(ctx context.Context) (Diagnostics, error) {
	var value Diagnostics
	err := client.get(ctx, "/v1/diagnostics", &value)
	if err == nil && value.SchemaVersion != DiagnosticsSchemaVersion {
		err = ErrProtocol
	}
	return value, err
}

func (client *Client) Trust(ctx context.Context) (Trust, error) {
	var value Trust
	err := client.get(ctx, "/v1/trust", &value)
	if err == nil && (value.SchemaVersion != TrustSchemaVersion || value.Peers == nil) {
		err = ErrProtocol
	}
	return value, err
}

func (client *Client) Topology(ctx context.Context) (Topology, error) {
	var value Topology
	err := client.get(ctx, "/v1/topology", &value)
	if err == nil && (value.SchemaVersion != TopologySchemaVersion || value.Peers == nil) {
		err = ErrProtocol
	}
	return value, err
}

func (client *Client) Connect(ctx context.Context, alias string) (OperationResult, error) {
	return client.operation(ctx, "/v1/connect", OperationRequest{SchemaVersion: OperationSchemaVersion, PeerAlias: alias, Fingerprint: PeerFingerprint(ctx)})
}

// Automatic reconnect must not override a manual stop that won the agent lock.
func (client *Client) ResumeConnection(ctx context.Context, alias string) (OperationResult, error) {
	return client.operation(ctx, "/v1/connect", OperationRequest{SchemaVersion: OperationSchemaVersion, PeerAlias: alias, Fingerprint: PeerFingerprint(ctx), AutomaticResume: true})
}

func (client *Client) SwitchInput(ctx context.Context, alias string) (OperationResult, error) {
	return client.operation(ctx, "/v1/input/switch", OperationRequest{SchemaVersion: OperationSchemaVersion, PeerAlias: alias, Fingerprint: PeerFingerprint(ctx)})
}

func (client *Client) Disconnect(ctx context.Context) (OperationResult, error) {
	return client.operation(ctx, "/v1/disconnect", OperationRequest{SchemaVersion: OperationSchemaVersion})
}

// Older agents can be safely stopped for replacement, but retain their manual
// latch if replacement fails. Never downgrade a rejected current-agent pause.
func (client *Client) PauseForMaintenance(ctx context.Context) (OperationResult, error) {
	info, err := client.Runtime(ctx)
	if err != nil {
		return OperationResult{}, err
	}
	if info.Generation < 226 {
		return client.Disconnect(ctx)
	}
	return client.operation(ctx, "/v1/disconnect", OperationRequest{SchemaVersion: OperationSchemaVersion, MaintenanceStop: true})
}

// PauseIdleForMaintenance never falls back to an ordinary disconnect.
func (client *Client) PauseIdleForMaintenance(ctx context.Context, peer string) (OperationResult, error) {
	return client.operation(ctx, "/v1/disconnect", OperationRequest{SchemaVersion: OperationSchemaVersion, MaintenanceStop: true, IdleMaintenancePeer: peer})
}

func (client *Client) Pair(ctx context.Context, request OperationRequest) (OperationResult, error) {
	request.SchemaVersion = OperationSchemaVersion
	return client.operation(ctx, "/v1/pair", request)
}

func (client *Client) SetInboundControl(ctx context.Context, fingerprint string, allow bool) (OperationResult, error) {
	return client.operation(ctx, "/v1/trust/inbound", OperationRequest{SchemaVersion: OperationSchemaVersion, Fingerprint: fingerprint, AllowInboundControl: &allow})
}

func (client *Client) RevokeTrust(ctx context.Context, fingerprint string) (OperationResult, error) {
	return client.operation(ctx, "/v1/trust/revoke", OperationRequest{SchemaVersion: OperationSchemaVersion, Fingerprint: fingerprint})
}

func (client *Client) SafeStop(ctx context.Context) (OperationResult, error) {
	var value OperationResult
	err := client.request(ctx, http.MethodPost, "/v1/safe-stop", nil, &value)
	if err == nil && value.SchemaVersion != ResultSchemaVersion {
		err = ErrProtocol
	}
	return value, err
}

func (client *Client) operation(ctx context.Context, path string, request OperationRequest) (OperationResult, error) {
	var value OperationResult
	err := client.request(ctx, http.MethodPost, path, request, &value)
	if err == nil && value.SchemaVersion != ResultSchemaVersion {
		err = ErrProtocol
	}
	return value, err
}

func (client *Client) get(ctx context.Context, path string, target any) error {
	return client.request(ctx, http.MethodGet, path, nil, target)
}

func (client *Client) request(ctx context.Context, method, path string, body, target any) error {
	return client.requestHeaders(ctx, method, path, body, target, nil)
}

func (client *Client) requestHeaders(ctx context.Context, method, path string, body, target any, headers map[string]string) error {
	return client.requestHeadersLimit(ctx, method, path, body, target, headers, maxResponseBytes)
}

func (client *Client) requestHeadersLimit(ctx context.Context, method, path string, body, target any, headers map[string]string, responseLimit int64) error {
	return client.requestWithAck(ctx, method, path, body, target, headers, responseLimit, nil)
}

func (client *Client) requestWithAck(ctx context.Context, method, path string, body, target any, headers map[string]string, responseLimit int64, ack *string) error {
	if client == nil || client.http == nil || client.credentials.Token == "" {
		return ErrUnavailable
	}
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return &requestError{ErrProtocol, "encode request", err}
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := client.newRequest(ctx, method, path, reader)
	if err != nil {
		return err
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.sendRequest(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if !strings.HasPrefix(response.Header.Get("Content-Type"), "application/json") {
		return fmt.Errorf("%w: unexpected content type", ErrProtocol)
	}
	if err := responseStatus(response.StatusCode); err != nil {
		return err
	}
	if ack != nil {
		*ack = response.Header.Get(workspaceStatusHeader)
	}
	return decodeResponse(response.Body, target, responseLimit)
}

func (client *Client) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, "http://"+client.credentials.Endpoint.Address+path, body)
	if err != nil {
		return nil, &requestError{ErrProtocol, "create request", err}
	}
	request.Header.Set("Authorization", "Bearer "+client.credentials.Token)
	return request, nil
}

func (client *Client) sendRequest(request *http.Request) (*http.Response, error) {
	response, err := client.http.Do(request)
	if err != nil {
		return nil, &requestError{ErrUnavailable, "request failed", err}
	}
	return response, nil
}

func responseStatus(status int) error {
	if status == http.StatusUnauthorized {
		return ErrAuthentication
	}
	if status == http.StatusNotFound {
		return ErrNotFound
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("%w: HTTP status %d", ErrProtocol, status)
	}
	return nil
}
