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

func TestWorkspaceHistoryRetention(t *testing.T) {
	base := t.TempDir()
	var ids []string
	for _, ch := range "abcdef" {
		p, err := SetWorkspaceTargets(base, WorkspaceStudy, WorkspaceTargets{InputPeer: strings.Repeat(string(ch), 64)})
		if err != nil {
			t.Fatal(err)
		}
		digest := ProfileDigest(p)
		ids = append(ids, digest)
		for range 2 {
			if _, err := BackupWorkspace(base, digest); err != nil {
				t.Fatal(err)
			}
		}
	}
	history, err := WorkspaceHistory(base)
	if err != nil || len(history) != 5 {
		t.Fatal(len(history), err)
	}
	if _, err := RestoreWorkspace(base, ids[5], ids[0]); err == nil {
		t.Fatal("evicted snapshot restored")
	}
	if p, err := RestoreWorkspace(base, ids[5], ids[1]); err != nil || ProfileDigest(p) != ids[1] {
		t.Fatal(err)
	}
}
