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
	Older    []WorkspaceProfilesResult      `json:"older,omitempty"`
	Digest   string                         `json:"digest,omitempty"`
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
	members := map[string]string{}
	for _, id := range []string{inputPeer, filePeer} {
		if id != "" {
			members[id] = ""
		}
	}
	if code := s.checkWorkspaceMembers(members); code != "" {
		return WorkspaceProfilesResult{Code: code}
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
		return WorkspaceProfilesResult{Code: "ok", Profiles: &profiles, Digest: appsettings.ProfileDigest(profiles)}
	}
}

func (s *WorkspaceService) checkWorkspaceMembers(members map[string]string) string {
	if !s.live() {
		return "unavailable"
	}
	if len(members) == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return "unavailable"
	}
	trust, err := client.Trust(ctx)
	if err != nil {
		return "unavailable"
	}
	paired := map[string]bool{}
	for _, peer := range trust.Peers {
		if !peer.Revoked {
			paired[peer.Fingerprint] = true
		}
	}
	for id := range members {
		if !paired[id] {
			return "stale_peer"
		}
	}
	return ""
}

func (s *WorkspaceService) SaveWorkspace(mode string, space appsettings.WorkspaceSpace) WorkspaceProfilesResult {
	if code := s.checkWorkspaceMembers(space.Members); code != "" {
		return WorkspaceProfilesResult{Code: code}
	}
	p, err := appsettings.SaveWorkspace(s.base, appsettings.WorkspaceMode(mode), space)
	return workspaceProfilesResult(p, err)
}

func (s *WorkspaceService) DeleteWorkspace(mode string) WorkspaceProfilesResult {
	if !s.live() {
		return WorkspaceProfilesResult{Code: "unavailable"}
	}
	p, err := appsettings.DeleteWorkspace(s.base, appsettings.WorkspaceMode(mode))
	return workspaceProfilesResult(p, err)
}

func (s *WorkspaceService) WorkspaceBackup() WorkspaceProfilesResult {
	if !s.live() {
		return WorkspaceProfilesResult{Code: "unavailable"}
	}
	result := workspaceProfilesResult(appsettings.ReadWorkspaceBackup(s.base))
	if result.Code == "ok" {
		if history, err := appsettings.WorkspaceHistory(s.base); err == nil && appsettings.ProfileDigest(history[0]) == result.Digest {
			for _, p := range history[1:] {
				result.Older = append(result.Older, workspaceProfilesResult(p, nil))
			}
		}
	}
	return result
}
func (s *WorkspaceService) BackupWorkspace(expected string) WorkspaceProfilesResult {
	if !s.live() {
		return WorkspaceProfilesResult{Code: "unavailable"}
	}
	return workspaceProfilesResult(appsettings.BackupWorkspace(s.base, expected))
}
func (s *WorkspaceService) RestoreWorkspace(expected, reviewed string) WorkspaceProfilesResult {
	if !s.live() {
		return WorkspaceProfilesResult{Code: "unavailable"}
	}
	p, err := appsettings.ReviewedBackup(s.base, reviewed)
	if err != nil || reviewed != appsettings.ProfileDigest(p) {
		return WorkspaceProfilesResult{Code: "invalid"}
	}
	members := map[string]string{}
	for _, space := range p.Spaces {
		for id := range space.Members {
			members[id] = ""
		}
	}
	if code := s.checkWorkspaceMembers(members); code != "" {
		return WorkspaceProfilesResult{Code: code}
	}
	return workspaceProfilesResult(appsettings.RestoreWorkspace(s.base, expected, reviewed))
}
