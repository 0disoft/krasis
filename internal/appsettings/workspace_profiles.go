package appsettings

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
)

const workspaceV2Name = "workspace-profiles-v2.json"
const workspaceMaxBytes = 64 << 10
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
	Spaces map[WorkspaceMode]WorkspaceSpace `json:"spaces,omitempty"`
	Schema int                              `json:"schema"`
	Active WorkspaceMode                    `json:"active"`
}

func (mode WorkspaceMode) valid() bool {
	return mode == WorkspaceAll || mode == WorkspaceHome || mode == WorkspaceStudy
}

func (targets WorkspaceTargets) valid() bool {
	return (targets.InputPeer == "" || validGroupPeer(targets.InputPeer)) &&
		(targets.FilePeer == "" || validGroupPeer(targets.FilePeer))
}

type WorkspaceSpace struct {
	Name    string            `json:"name"`
	Members map[string]string `json:"members"`
	Targets WorkspaceTargets  `json:"targets"`
}

func (s WorkspaceSpace) valid() bool {
	if !s.Targets.valid() || s.Members == nil || len(s.Members) > 64 || !validGroupName(s.Name) || strings.TrimSpace(s.Name) != s.Name {
		return false
	}
	for id, label := range s.Members {
		if !validGroupPeer(id) || !validGroupName(label) || strings.TrimSpace(label) != label {
			return false
		}
	}
	for _, id := range []string{s.Targets.InputPeer, s.Targets.FilePeer} {
		if _, ok := s.Members[id]; id != "" && !ok {
			return false
		}
	}
	return true
}

func (p WorkspaceProfiles) valid() bool {
	if p.Schema != 2 || len(p.Spaces) > 18 {
		return false
	}
	if _, ok := p.Spaces[p.Active]; !ok && p.Active != WorkspaceAll {
		return false
	}
	for _, mode := range []WorkspaceMode{WorkspaceHome, WorkspaceStudy} {
		if _, ok := p.Spaces[mode]; !ok {
			return false
		}
	}
	for mode, space := range p.Spaces {
		if !space.valid() {
			return false
		}
		if mode != WorkspaceHome && mode != WorkspaceStudy {
			if _, err := hex.DecodeString(string(mode)); err != nil || len(mode) != 32 || space.Name == "" {
				return false
			}
		}
		for other, v := range p.Spaces {
			if mode != other && space.Name != "" && strings.EqualFold(space.Name, v.Name) {
				return false
			}
		}
	}
	return true
}

func LoadWorkspaceProfiles(base string) (WorkspaceProfiles, error) {
	var p WorkspaceProfiles
	err := read(base, workspaceV2Name, &p)
	if errors.Is(err, os.ErrNotExist) {
		var legacy struct {
			Schema int              `json:"schema"`
			Active WorkspaceMode    `json:"active"`
			Home   WorkspaceTargets `json:"home"`
			Study  WorkspaceTargets `json:"study"`
		}
		err = read(base, workspaceProfilesName, &legacy)
		if errors.Is(err, os.ErrNotExist) {
			legacy.Schema, legacy.Active, err = 1, WorkspaceAll, nil
		}
		if err != nil {
			return WorkspaceProfiles{}, err
		}
		if legacy.Schema != 1 || !legacy.Active.valid() {
			return WorkspaceProfiles{}, errInvalidDocument
		}
		p = WorkspaceProfiles{Schema: 2, Active: legacy.Active, Spaces: map[WorkspaceMode]WorkspaceSpace{}}
		for mode, targets := range map[WorkspaceMode]WorkspaceTargets{WorkspaceHome: legacy.Home, WorkspaceStudy: legacy.Study} {
			space := WorkspaceSpace{Members: map[string]string{}, Targets: targets}
			space.includeTargets()
			p.Spaces[mode] = space
		}
	}
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	if !p.valid() {
		return WorkspaceProfiles{}, errInvalidDocument
	}
	return p, nil
}

func (s WorkspaceSpace) includeTargets() {
	for _, id := range []string{s.Targets.InputPeer, s.Targets.FilePeer} {
		if _, exists := s.Members[id]; id != "" && !exists {
			s.Members[id] = ""
		}
	}
}

func SelectWorkspaceProfile(base string, mode WorkspaceMode) (WorkspaceProfiles, error) {
	return updateWorkspaceProfiles(base, func(p *WorkspaceProfiles) error { p.Active = mode; return nil })
}
func SetWorkspaceTargets(base string, mode WorkspaceMode, targets WorkspaceTargets) (WorkspaceProfiles, error) {
	return updateWorkspaceProfiles(base, func(p *WorkspaceProfiles) error {
		s, ok := p.Spaces[mode]
		if !ok {
			return ErrInvalidWorkspaceProfile
		}
		s.Targets = targets
		s.includeTargets()
		p.Spaces[mode] = s
		return nil
	})
}

// Empty mode creates a new profile. Editing an existing profile never changes
// its identity or reassigns any running session.
func SaveWorkspace(base string, mode WorkspaceMode, s WorkspaceSpace) (WorkspaceProfiles, error) {
	return updateWorkspaceProfiles(base, func(p *WorkspaceProfiles) error {
		if mode == "" {
			var id [16]byte
			if _, err := rand.Read(id[:]); err != nil {
				return err
			}
			mode = WorkspaceMode(hex.EncodeToString(id[:]))
			p.Active = mode
		} else if _, ok := p.Spaces[mode]; !ok {
			return ErrInvalidWorkspaceProfile
		}
		p.Spaces[mode] = s
		return nil
	})
}

func DeleteWorkspace(base string, mode WorkspaceMode) (WorkspaceProfiles, error) {
	return updateWorkspaceProfiles(base, func(p *WorkspaceProfiles) error {
		if _, ok := p.Spaces[mode]; !ok || mode.valid() {
			return ErrInvalidWorkspaceProfile
		}
		delete(p.Spaces, mode)
		if p.Active == mode {
			p.Active = WorkspaceAll
		}
		return nil
	})
}
func updateWorkspaceProfiles(base string, change func(*WorkspaceProfiles) error) (WorkspaceProfiles, error) {
	lock, err := LockPreferences(base)
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	defer lock.Close()
	p, err := LoadWorkspaceProfiles(base)
	if err != nil {
		return WorkspaceProfiles{}, err
	}
	if err = change(&p); err != nil {
		return WorkspaceProfiles{}, err
	}
	encoded, err := json.Marshal(p)
	if err != nil || len(encoded) > workspaceMaxBytes || !p.valid() {
		return WorkspaceProfiles{}, ErrInvalidWorkspaceProfile
	}
	if err = write(base, workspaceV2Name, p); err != nil {
		return WorkspaceProfiles{}, err
	}
	return p, nil
}
