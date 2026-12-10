package appsettings

import (
	"errors"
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
	if got, err := LoadWorkspaceProfiles(base); err != nil || got != (WorkspaceProfiles{Schema: 1, Active: WorkspaceAll}) {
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
	if got, err := LoadWorkspaceProfiles(base); err != nil || got != (WorkspaceProfiles{Schema: 1, Active: WorkspaceStudy, Home: home, Study: study}) {
		t.Fatal(got, err)
	}
	if _, err := SetWorkspaceTargets(base, WorkspaceStudy, WorkspaceTargets{FilePeer: "192.168.1.9"}); !errors.Is(err, ErrInvalidWorkspaceProfile) {
		t.Fatal(err)
	}
	if _, err := SelectWorkspaceProfile(base, "Automatic"); !errors.Is(err, ErrInvalidWorkspaceProfile) {
		t.Fatal(err)
	}
	if got, err := SetWorkspaceTargets(base, WorkspaceStudy, WorkspaceTargets{}); err != nil || got.Study != (WorkspaceTargets{}) || got.Home != home || got.Active != WorkspaceStudy {
		t.Fatal(got, err)
	}
	if got, err := LoadResume(base); err != nil || got != resume {
		t.Fatal(got, err)
	}
	if groups, err := LoadDeviceGroups(base); err != nil || groups[left] != "Living room" {
		t.Fatal(groups, err)
	}
}
