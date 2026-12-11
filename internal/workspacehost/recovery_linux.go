//go:build linux && desktop

package workspacehost

import (
	"context"
	"errors"

	"github.com/0disoft/krasis/internal/localapi"
)

type linuxRecoveryClient interface {
	Runtime(context.Context) (localapi.RuntimeInfo, error)
	Status(context.Context) (localapi.Status, error)
	StopForUpgrade(context.Context, string, int, string) (localapi.OperationResult, error)
}

func recoverLinuxAgent(ctx context.Context, client linuxRecoveryClient, start func(context.Context, string) error) string {
	info, err := client.Runtime(ctx)
	if errors.Is(err, localapi.ErrUnavailable) || errors.Is(err, localapi.ErrTransport) {
		if err := start(ctx, ""); err != nil {
			return "linux_recovery_failed"
		}
		return ""
	}
	if err != nil {
		return "linux_recovery_failed"
	}
	if info.Protocol != localapi.AgentProtocol || info.Generation > localapi.AgentGeneration {
		return "agent_incompatible"
	}
	status, err := client.Status(ctx)
	if err != nil {
		return "linux_recovery_failed"
	}
	if status.State != "FAULTED" {
		return ""
	}
	// Use the resident's instance, crash-guard and idle checks. An empty
	// target build cannot authorize stopping for an update already applying.
	if !retirePackagedAgent(ctx, client, info.Instance, "") {
		return "linux_recovery_failed"
	}
	if err := start(ctx, info.Instance); err != nil {
		return "linux_recovery_failed"
	}
	return ""
}
