//go:build linux && desktop

package workspacehost

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/0disoft/krasis/internal/localapi"
)

func TestLinuxRecoveryReplacesOnlyFaultedOrMissingAgent(t *testing.T) {
	for _, tc := range []struct {
		name, state, wantCode string
		probeErr, startErr    error
		stopResults           []string
		wantCalls             []string
	}{
		{name: "faulted", state: "FAULTED", stopResults: []string{"guard_exit_pending", "upgrade_stop_requested"},
			wantCalls: []string{"runtime", "status", "stop:old-instance", "stop:old-instance", "start:old-instance"}},
		{name: "became active", state: "FAULTED", stopResults: []string{"active_session_requires_disconnect"},
			wantCode: "linux_recovery_failed", wantCalls: []string{"runtime", "status", "stop:old-instance"}},
		{name: "active", state: "CONNECTED", wantCalls: []string{"runtime", "status"}},
		{name: "healthy", state: "LOCAL", wantCalls: []string{"runtime", "status"}},
		{name: "missing", probeErr: localapi.ErrUnavailable, wantCalls: []string{"runtime", "start:"}},
		{name: "invalid credentials", probeErr: localapi.ErrAuthentication,
			wantCode: "linux_recovery_failed", wantCalls: []string{"runtime"}},
		{name: "replacement failed", state: "FAULTED", stopResults: []string{"upgrade_stop_requested"}, startErr: errors.New("failed to start"),
			wantCode: "linux_recovery_failed", wantCalls: []string{"runtime", "status", "stop:old-instance", "start:old-instance"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &linuxRecoveryTestClient{t: t, state: tc.state, probeErr: tc.probeErr, stopResults: tc.stopResults}
			code := recoverLinuxAgent(t.Context(), client, func(_ context.Context, instance string) error {
				client.calls = append(client.calls, "start:"+instance)
				return tc.startErr
			})
			if code != tc.wantCode || !reflect.DeepEqual(client.calls, tc.wantCalls) {
				t.Fatalf("recoverLinuxAgent = %q, %v; want %q, %v", code, client.calls, tc.wantCode, tc.wantCalls)
			}
		})
	}
}

type linuxRecoveryTestClient struct {
	t           *testing.T
	state       string
	probeErr    error
	stopResults []string
	calls       []string
}

func (c *linuxRecoveryTestClient) Runtime(context.Context) (localapi.RuntimeInfo, error) {
	c.calls = append(c.calls, "runtime")
	return localapi.RuntimeInfo{Instance: "old-instance", Generation: localapi.AgentGeneration, Protocol: localapi.AgentProtocol}, c.probeErr
}

func (c *linuxRecoveryTestClient) Status(context.Context) (localapi.Status, error) {
	c.calls = append(c.calls, "status")
	return localapi.Status{State: c.state}, nil
}

func (c *linuxRecoveryTestClient) StopForUpgrade(_ context.Context, instance string, _ int, revision string) (localapi.OperationResult, error) {
	c.calls = append(c.calls, "stop:"+instance)
	if revision != "" || len(c.stopResults) == 0 {
		c.t.Fatal("unexpected stop request")
	}
	code := c.stopResults[0]
	c.stopResults = c.stopResults[1:]
	status := "REJECTED"
	if code == "upgrade_stop_requested" {
		status = "COMPLETED"
	}
	return localapi.OperationResult{Status: status, Code: code}, nil
}
