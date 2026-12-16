//go:build (windows || linux) && desktop

package workspacehost

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
)

func (s *WorkspaceService) ThreeDeviceLayout() localapi.ThreeDeviceResult {
	return s.threeDeviceLayout(nil)
}

func (s *WorkspaceService) SetFourDeviceLayout(first, second, third string) localapi.ThreeDeviceResult {
	return s.threeDeviceLayout(&appsettings.ThreeDeviceLayout{First: first, Second: second, Third: third})
}

func (s *WorkspaceService) SetThreeDeviceLayout(first, second string) localapi.ThreeDeviceResult {
	return s.threeDeviceLayout(&appsettings.ThreeDeviceLayout{First: first, Second: second})
}

func (s *WorkspaceService) threeDeviceLayout(layout *appsettings.ThreeDeviceLayout) localapi.ThreeDeviceResult {
	if s.live() {
		ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
		defer cancel()
		if client, err := localapi.OpenClient(s.control); err == nil {
			if current, err := client.Runtime(ctx); err == nil && current.Generation < localapi.ThreeDeviceGeneration {
				return localapi.ThreeDeviceResult{Code: "preview_upgrade"}
			}
			if value, err := client.ThreeDevices(ctx, localapi.ThreeDeviceRequest{Layout: layout}); err == nil {
				return value
			}
		}
	}
	return localapi.ThreeDeviceResult{Code: "unavailable"}
}
