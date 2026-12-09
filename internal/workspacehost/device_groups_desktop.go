//go:build (windows || linux) && desktop

package workspacehost

import (
	"context"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
)

type DeviceGroupsResult struct {
	Code   string            `json:"code"`
	Groups map[string]string `json:"groups,omitempty"`
}

func (s *WorkspaceService) DeviceGroups() DeviceGroupsResult {
	groups, err := appsettings.LoadDeviceGroups(s.base)
	return deviceGroupsResult(groups, err)
}

func (s *WorkspaceService) SetDeviceGroup(fingerprint, group string) DeviceGroupsResult {
	unavailable := DeviceGroupsResult{Code: "unavailable"}
	if !s.live() {
		return unavailable
	}
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return unavailable
	}
	trust, err := client.Trust(ctx)
	if err != nil {
		return unavailable
	}
	for _, peer := range trust.Peers {
		if peer.Fingerprint == fingerprint && !peer.Revoked {
			groups, err := appsettings.SetDeviceGroup(s.base, fingerprint, group)
			return deviceGroupsResult(groups, err)
		}
	}
	return DeviceGroupsResult{Code: "stale_peer"}
}

func deviceGroupsResult(groups map[string]string, err error) DeviceGroupsResult {
	switch {
	case errors.Is(err, appsettings.ErrInvalidDeviceGroup):
		return DeviceGroupsResult{Code: "invalid"}
	case err != nil:
		return DeviceGroupsResult{Code: "unavailable"}
	default:
		return DeviceGroupsResult{Code: "ok", Groups: groups}
	}
}
