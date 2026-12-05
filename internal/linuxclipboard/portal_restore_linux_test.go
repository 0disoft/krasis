package linuxclipboard

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0disoft/krasis/internal/peercredentials"
	"golang.org/x/sys/unix"
)

func TestClipboardRestoreRefusesUnsafeFiles(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "public", "fifo", "malformed", "oversize"} {
		t.Run(kind, func(t *testing.T) {
			root := privateTokenRoot(t)
			dir, err := peercredentials.OpenProtectedDirectory(root, false)
			if err != nil {
				t.Fatal(err)
			}
			defer dir.Close()
			file := filepath.Join(root, clipboardRestoreFile)
			outside := filepath.Join(filepath.Dir(root), "unrelated")
			if err := os.WriteFile(outside, []byte(testRestoreOne), 0o600); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "symlink":
				err = os.Symlink(outside, file)
			case "hardlink":
				err = os.Link(outside, file)
			case "public":
				err = os.WriteFile(file, []byte(testRestoreOne), 0o644)
			case "fifo":
				err = unix.Mkfifo(file, 0o600)
			case "malformed":
				err = os.WriteFile(file, []byte("not a restore token"), 0o600)
			case "oversize":
				err = os.WriteFile(file, []byte(testRestoreOne+"\n"), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if token, err := takeClipboardRestoreToken(dir); err == nil || token != "" {
				t.Fatal("unsafe restore credential accepted")
			}
			err = saveClipboardRestoreToken(dir, testRestoreTwo)
			unsafeEntry := kind == "symlink" || kind == "hardlink" || kind == "fifo"
			if unsafeEntry != (err != nil) {
				t.Fatalf("unexpected storage outcome: %v", err)
			}
			if data, err := os.ReadFile(outside); err != nil || string(data) != testRestoreOne {
				t.Fatal("unrelated file was changed", err)
			}
		})
	}
}
