package appsettings

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestWorkspaceProfilesKeepIndependentDefaultsAndExistingPreferences(t *testing.T) {
	base := t.TempDir()
	left, right, desk := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	resume := Resume{Alias: "Room", Fingerprint: left}
	if err := SaveResume(base, resume); err != nil {
		t.Fatal(err)
	}
	if _, err := SetDeviceGroup(base, left, "Living room"); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadWorkspaceProfiles(base); err != nil || got.Schema != 2 || got.Active != WorkspaceAll || len(got.Spaces) != 2 || len(got.Spaces[WorkspaceHome].Members) != 0 || len(got.Spaces[WorkspaceStudy].Members) != 0 {
		t.Fatal(got, err)
	}
	home := WorkspaceTargets{InputPeer: left, FilePeer: desk}
	study := WorkspaceTargets{InputPeer: right}
	if _, err := SetWorkspaceTargets(base, WorkspaceHome, home); err != nil {
		t.Fatal(err)
	}
	if _, err := SetWorkspaceTargets(base, WorkspaceStudy, study); err != nil {
		t.Fatal(err)
	}
	if _, err := SelectWorkspaceProfile(base, WorkspaceStudy); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadWorkspaceProfiles(base); err != nil || got.Schema != 2 || got.Active != WorkspaceStudy || got.Spaces[WorkspaceHome].Targets != home || got.Spaces[WorkspaceStudy].Targets != study {
		t.Fatal(got, err)
	}
	if _, err := SetWorkspaceTargets(base, WorkspaceStudy, WorkspaceTargets{FilePeer: "192.168.1.9"}); !errors.Is(err, ErrInvalidWorkspaceProfile) {
		t.Fatal(err)
	}
	if _, err := SelectWorkspaceProfile(base, "Automatic"); !errors.Is(err, ErrInvalidWorkspaceProfile) {
		t.Fatal(err)
	}
	if got, err := SetWorkspaceTargets(base, WorkspaceStudy, WorkspaceTargets{}); err != nil || got.Spaces[WorkspaceStudy].Targets != (WorkspaceTargets{}) || got.Spaces[WorkspaceHome].Targets != home || got.Active != WorkspaceStudy {
		t.Fatal(got, err)
	}
	if got, err := LoadResume(base); err != nil || got != resume {
		t.Fatal(got, err)
	}
	if groups, err := LoadDeviceGroups(base); err != nil || groups[left] != "Living room" {
		t.Fatal(groups, err)
	}
}

func TestWorkspaceMigrationAndCustomLifecycle(t *testing.T) {
	base := t.TempDir()
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	home, study := WorkspaceTargets{InputPeer: a, FilePeer: b}, WorkspaceTargets{InputPeer: b}
	legacy := map[string]any{"schema": 1, "active": "HOME", "home": home, "study": study}
	if err := write(base, workspaceProfilesName, legacy); err != nil {
		t.Fatal(err)
	}
	p, err := LoadWorkspaceProfiles(base)
	if err != nil || p.Active != WorkspaceHome || p.Spaces[WorkspaceHome].Targets != home || len(p.Spaces[WorkspaceHome].Members) != 2 || p.Spaces[WorkspaceStudy].Targets != study {
		t.Fatal(p, err)
	}
	s := WorkspaceSpace{Name: "연구실", Members: map[string]string{a: "왼쪽", b: "Desktop"}, Targets: home}
	p, err = SaveWorkspace(base, "", s)
	id := p.Active
	if err != nil || len(id) != 32 {
		t.Fatal(p, err)
	}
	s.Name = "Office"
	if _, err = SaveWorkspace(base, id, s); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []WorkspaceSpace{{Name: "office", Members: map[string]string{}}, {Name: "bad\nname", Members: map[string]string{}}, {Name: "Other", Members: map[string]string{a: ""}, Targets: home}, {Name: "Other", Members: map[string]string{a: "\u202e"}}} {
		if _, err := SaveWorkspace(base, "", bad); !errors.Is(err, ErrInvalidWorkspaceProfile) {
			t.Fatal(bad, err)
		}
	}
	if _, err := DeleteWorkspace(base, WorkspaceHome); !errors.Is(err, ErrInvalidWorkspaceProfile) {
		t.Fatal(err)
	}
	p, err = LoadWorkspaceProfiles(base)
	if err != nil || p.Active != id || p.Spaces[id].Name != "Office" || p.Spaces[id].Members[a] != "왼쪽" || p.Spaces[id].Targets != home {
		t.Fatal(p, err)
	}
	p, err = DeleteWorkspace(base, id)
	if err != nil || p.Active != WorkspaceAll || len(p.Spaces) != 2 || p.Spaces[WorkspaceStudy].Targets != study {
		t.Fatal(p, err)
	}
	if _, err := SaveWorkspace(base, id, s); !errors.Is(err, ErrInvalidWorkspaceProfile) {
		t.Fatal("deleted workspace recreated")
	}
	var old struct {
		Schema      int
		Active      string
		Home, Study WorkspaceTargets
	}
	if err := read(base, workspaceProfilesName, &old); err != nil || old.Active != "HOME" || old.Home != home || old.Study != study {
		t.Fatal("legacy changed", err)
	}
}

func TestWorkspaceBoundedStorageAndNoFallbackOnInvalidV2(t *testing.T) {
	base := t.TempDir()
	members := map[string]string{}
	for i := 0; i < 64; i++ {
		members[fmt.Sprintf("%064x", i)] = strings.Repeat("가", 48)
	}
	for i := 0; i < 4; i++ {
		if _, err := SaveWorkspace(base, "", WorkspaceSpace{Name: fmt.Sprint(i), Members: members}); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := SaveWorkspace(base, "", WorkspaceSpace{Name: "Too large", Members: members}); !errors.Is(err, ErrInvalidWorkspaceProfile) {
		t.Fatal(err)
	}
	if p, err := LoadWorkspaceProfiles(base); err != nil || len(p.Spaces) != 6 {
		t.Fatal(err, len(p.Spaces))
	}
	if err := write(base, workspaceV2Name, map[string]int{"schema": 99}); err != nil {
		t.Fatal(err)
	}
	if _, err := SelectWorkspaceProfile(base, WorkspaceHome); !errors.Is(err, errInvalidDocument) {
		t.Fatal("invalid v2 overwritten", err)
	}
}
