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
