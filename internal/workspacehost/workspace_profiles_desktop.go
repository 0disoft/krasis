//go:build (windows || linux) && desktop

package workspacehost

import (
	"context"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
)

type WorkspaceProfilesResult struct {
	Code     string                         `json:"code"`
	Profiles *appsettings.WorkspaceProfiles `json:"profiles,omitempty"`
}

func (s *WorkspaceService) WorkspaceProfiles() WorkspaceProfilesResult {
	profiles, err := appsettings.LoadWorkspaceProfiles(s.base)
	return workspaceProfilesResult(profiles, err)
}

func (s *WorkspaceService) SelectWorkspaceProfile(mode string) WorkspaceProfilesResult {
	if !s.live() {
		return WorkspaceProfilesResult{Code: "unavailable"}
	}
	profiles, err := appsettings.SelectWorkspaceProfile(s.base, appsettings.WorkspaceMode(mode))
	return workspaceProfilesResult(profiles, err)
}

func (s *WorkspaceService) SetWorkspaceTargets(mode, inputPeer, filePeer string) WorkspaceProfilesResult {
	unavailable := WorkspaceProfilesResult{Code: "unavailable"}
	if !s.live() {
		return unavailable
	}
	if inputPeer != "" || filePeer != "" {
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
		inputPaired, filePaired := inputPeer == "", filePeer == ""
		for _, peer := range trust.Peers {
			if !peer.Revoked {
				inputPaired = inputPaired || peer.Fingerprint == inputPeer
				filePaired = filePaired || peer.Fingerprint == filePeer
			}
		}
		if !inputPaired || !filePaired {
			return WorkspaceProfilesResult{Code: "stale_peer"}
		}
	}
	profiles, err := appsettings.SetWorkspaceTargets(s.base, appsettings.WorkspaceMode(mode), appsettings.WorkspaceTargets{InputPeer: inputPeer, FilePeer: filePeer})
	return workspaceProfilesResult(profiles, err)
}

func workspaceProfilesResult(profiles appsettings.WorkspaceProfiles, err error) WorkspaceProfilesResult {
	switch {
	case errors.Is(err, appsettings.ErrInvalidWorkspaceProfile):
		return WorkspaceProfilesResult{Code: "invalid"}
	case err != nil:
		return WorkspaceProfilesResult{Code: "unavailable"}
	default:
		return WorkspaceProfilesResult{Code: "ok", Profiles: &profiles}
	}
}
