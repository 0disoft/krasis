package appsettings

import (
	"strings"
	"testing"
)

func TestProfileBackupReview(t *testing.T) {
	base := t.TempDir()
	p, err := LoadWorkspaceProfiles(base)
	if err != nil {
		t.Fatal(err)
	}
	old := ProfileDigest(p)
	if _, err := BackupWorkspace(base, old); err != nil {
		t.Fatal(err)
	}
	fp := strings.Repeat("b", 64)
	changed, err := SetWorkspaceTargets(base, WorkspaceStudy, WorkspaceTargets{InputPeer: fp})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SetDeviceGroup(base, fp, "Desk"); err != nil {
		t.Fatal(err)
	}
	current := ProfileDigest(changed)
	if _, err := RestoreWorkspace(base, old, old); err == nil {
		t.Fatal("overwrote changed state")
	}
	if _, err := RestoreWorkspace(base, current, current); err == nil {
		t.Fatal("unreviewed snapshot")
	}
	if restored, err := RestoreWorkspace(base, current, old); err != nil || ProfileDigest(restored) != old {
		t.Fatal(err)
	}
	if groups, err := LoadDeviceGroups(base); err != nil || groups[fp] != "Desk" {
		t.Fatal("unrelated preference changed")
	}
}
