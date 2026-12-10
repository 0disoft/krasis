package appsettings

import (
	"errors"
	"os"
)

const workspaceProfilesName = "workspace-profiles.json"

var ErrInvalidWorkspaceProfile = errors.New("invalid workspace profile")

type WorkspaceMode string

const (
	WorkspaceAll   WorkspaceMode = "ALL"
	WorkspaceHome  WorkspaceMode = "HOME"
	WorkspaceStudy WorkspaceMode = "STUDY"
)

type WorkspaceTargets struct {
	InputPeer string `json:"inputPeer"`
	FilePeer  string `json:"filePeer"`
}

type WorkspaceProfiles struct {
	Schema int              `json:"schema"`
	Active WorkspaceMode    `json:"active"`
	Home   WorkspaceTargets `json:"home"`
	Study  WorkspaceTargets `json:"study"`
}

func (mode WorkspaceMode) valid() bool {
	return mode == WorkspaceAll || mode == WorkspaceHome || mode == WorkspaceStudy
}

func (targets WorkspaceTargets) valid() bool {
	return (targets.InputPeer == "" || validGroupPeer(targets.InputPeer)) &&
		(targets.FilePeer == "" || validGroupPeer(targets.FilePeer))
}

func LoadWorkspaceProfiles(base string) (WorkspaceProfiles, error) {
	var profiles WorkspaceProfiles
	err := read(base, workspaceProfilesName, &profiles)
	if errors.Is(err, os.ErrNotExist) {
		return WorkspaceProfiles{Schema: 1, Active: WorkspaceAll}, nil
	}
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	if profiles.Schema != 1 || !profiles.Active.valid() || !profiles.Home.valid() || !profiles.Study.valid() {
		return WorkspaceProfiles{}, errInvalidDocument
	}
	return profiles, nil
}

func SelectWorkspaceProfile(base string, mode WorkspaceMode) (WorkspaceProfiles, error) {
	if !mode.valid() {
		return WorkspaceProfiles{}, ErrInvalidWorkspaceProfile
	}
	return updateWorkspaceProfiles(base, func(profiles *WorkspaceProfiles) { profiles.Active = mode })
}

func SetWorkspaceTargets(base string, mode WorkspaceMode, targets WorkspaceTargets) (WorkspaceProfiles, error) {
	if (mode != WorkspaceHome && mode != WorkspaceStudy) || !targets.valid() {
		return WorkspaceProfiles{}, ErrInvalidWorkspaceProfile
	}
	return updateWorkspaceProfiles(base, func(profiles *WorkspaceProfiles) {
		if mode == WorkspaceHome {
			profiles.Home = targets
		} else {
			profiles.Study = targets
		}
	})
}

func updateWorkspaceProfiles(base string, change func(*WorkspaceProfiles)) (WorkspaceProfiles, error) {
	lock, err := LockPreferences(base)
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	defer lock.Close()
	profiles, err := LoadWorkspaceProfiles(base)
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	change(&profiles)
	if err := write(base, workspaceProfilesName, profiles); err != nil {
		return WorkspaceProfiles{}, err
	}
	return profiles, nil
}
