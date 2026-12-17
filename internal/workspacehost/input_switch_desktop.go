//go:build (windows || linux) && desktop

package workspacehost

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
)

// InputSwitchProgress is only polled while the manual switch call is pending.
// It stays independent of the native mutation lock and never changes recovery.
func (s *WorkspaceService) InputSwitchProgress() *localapi.InputSwitchStatus {
	if !s.live() {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return nil
	}
	status, err := client.WorkspaceStatusV6(ctx)
	if err != nil {
		return nil
	}
	return status.InputSwitch
}

// ConfirmNetwork authorizes a local adapter hint, never a remote address.
func (s *WorkspaceService) ConfirmNetwork(alias, fingerprint string) bool {
	if !s.live() {
		return false
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return false
	}
	result, err := client.Connection(ctx, localapi.ConnectionRequest{Action: "CONFIRM_NETWORK", PeerAlias: alias, Fingerprint: fingerprint})
	return err == nil && result.Status == "COMPLETED" && result.Code == "network_selected"
}
