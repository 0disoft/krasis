package appsettings

import (
	"errors"
	"strings"
	"syscall"
	"testing"

	"github.com/0disoft/krasis/internal/securefs"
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

func TestWorkspaceDiskFullPreservesHistory(t *testing.T) {
	base := t.TempDir()
	var p WorkspaceProfiles
	for _, letter := range "abcdef" {
		var err error
		p, err = SetWorkspaceTargets(base, WorkspaceStudy, WorkspaceTargets{InputPeer: strings.Repeat(string(letter), 64)})
		if err != nil {
			t.Fatal(err)
		}
		if letter != 'f' {
			if _, err = BackupWorkspace(base, ProfileDigest(p)); err != nil {
				t.Fatal(err)
			}
		}
	}
	before, err := WorkspaceHistory(base)
	if err != nil || len(before) != 5 {
		t.Fatal(err)
	}
	for fail := 1; fail <= 3; fail++ {
		n := 0
		_, err := backupWorkspace(base, ProfileDigest(p), func(dir *securefs.Directory, value any) (string, error) {
			n++
			if n == fail {
				return "", syscall.ENOSPC
			}
			return stageSetting(dir, value)
		})
		if !errors.Is(err, syscall.ENOSPC) {
			t.Fatal(err)
		}
		after, err := WorkspaceHistory(base)
		if err != nil || len(after) != len(before) {
			t.Fatal(err)
		}
		for i := range before {
			if ProfileDigest(before[i]) != ProfileDigest(after[i]) {
				t.Fatal("eviction on staging failure")
			}
		}
	}
	if _, err = BackupWorkspace(base, ProfileDigest(p)); err != nil {
		t.Fatal(err)
	}
}

func TestRebackupRestoredWorkspaceKeepsDistinctHistory(t *testing.T) {
	base := t.TempDir()
	var digests []string
	for _, name := range []string{"A", "B", "C", "D", "E"} {
		p, err := SaveWorkspace(base, WorkspaceHome, WorkspaceSpace{Name: name, Members: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		digest := ProfileDigest(p)
		if _, err := BackupWorkspace(base, digest); err != nil {
			t.Fatal(err)
		}
		digests = append(digests, digest)
	}
	restored, err := RestoreWorkspace(base, digests[4], digests[3])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BackupWorkspace(base, ProfileDigest(restored)); err != nil {
		t.Fatal(err)
	}
	history, err := WorkspaceHistory(base)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range history {
		names = append(names, p.Spaces[WorkspaceHome].Name)
	}
	if got := strings.Join(names, ","); got != "D,E,C,B,A" {
		t.Fatalf("history after backing up restored D = %s, want D,E,C,B,A", got)
	}
	if _, err := RestoreWorkspace(base, digests[3], digests[0]); err != nil {
		t.Fatalf("restore oldest distinct backup: %v", err)
	}
}
