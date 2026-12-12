package peerupdate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFolderPreviewRejectsConflictsBeforeConfirmation(t *testing.T) {
	for _, name := range []string{"report", "report/part"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0700); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{"Report", name} {
				if err := os.WriteFile(filepath.Join(root, path), []byte(path), 0600); err != nil {
					t.Fatal(err)
				}
			}
			selection := PreviewFolder(root, nil)
			if selection.Code != "invalid_file" || selection.ID != "" {
				t.Fatalf("conflict returned %q", selection.Code)
			}
			if _, _, ok := selection.Confirm(); ok {
				t.Fatal("confirmed conflicting selection")
			}
			if err := os.Rename(filepath.Join(root, "Report"), filepath.Join(root, "Distinct")); err != nil {
				t.Fatal(err)
			}
			valid := PreviewFolder(root, nil)
			if _, paths, ok := valid.Confirm(); !ok || len(paths) != 2 {
				t.Fatalf("valid preview failed: %s", valid.Code)
			}
		})
	}
}
