package peerupdate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFolderPreviewRejectsConflictsBeforeConfirmation(t *testing.T) {
	for _, pair := range [][2]string{
		{"Report", "report"}, {"Report", "report/part"},
		{"σ.txt", "ς.txt"}, {"σ", "ς/part"}, {"σ/one", "ς/two"},
	} {
		first, name := pair[0], pair[1]
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for _, path := range []string{first, name} {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0700); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(filepath.Join(root, path), []byte(path), 0600); err != nil {
					t.Fatal(err)
				}
			}
			peer := strings.Repeat("a", 64)
			sender := openFileAgentGeneration(t, t.TempDir(), 626)
			observeLarge(sender, peer)
			paths := []string{filepath.Join(root, first), filepath.Join(root, name)}
			if code := sender.QueueSelection(t.Context(), peer, root, paths, func() bool { return true }); code != "invalid_file" {
				t.Fatalf("queue accepted conflicting paths: %s", code)
			}
			selection := PreviewFolder(root, nil)
			if selection.Code != "invalid_file" || selection.ID != "" {
				t.Fatalf("conflict returned %q", selection.Code)
			}
			if _, _, ok := selection.Confirm(); ok {
				t.Fatal("confirmed conflicting selection")
			}
			if err := os.Rename(filepath.Join(root, first), filepath.Join(root, "Distinct")); err != nil {
				t.Fatal(err)
			}
			valid := PreviewFolder(root, nil)
			if _, paths, ok := valid.Confirm(); !ok || len(paths) != 2 {
				t.Fatalf("valid preview failed: %s", valid.Code)
			}
		})
	}
}
