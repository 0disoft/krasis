package updatebundle

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

func TestVerifyDirectorySharesArchiveValidationAndBindsAuthenticatedBytes(t *testing.T) {
	for _, names := range [][]string{legacyNames, currentNames, selectedNames(installerNames, true, true)} {
		data := fixtureLayout(t, names, InstallerBundleGeneration)
		bundle, err := read(bytes.NewReader(data), int64(len(data)), func(string, []byte, string) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		parent, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer parent.Close()
		id := strings.Repeat("a", 32)
		if err := bundle.Stage(parent, id); err != nil {
			t.Fatal(err)
		}
		dir, err := parent.OpenRoot(id)
		if err != nil {
			t.Fatal(err)
		}
		defer dir.Close()
		verify := func(authenticated *Bundle) (DirectoryMetadata, error) {
			var opened []*os.File
			defer func() {
				for _, file := range opened {
					_ = file.Close()
				}
			}()
			seen := make(map[string]bool)
			return verifyDirectory(func(name string) (*os.File, error) {
				if seen[name] {
					t.Fatalf("opened %s more than once", name)
				}
				seen[name] = true
				file, err := dir.Open(name)
				if err == nil {
					opened = append(opened, file)
				}
				return file, err
			}, authenticated, func(name string, file io.ReaderAt, revision string) error {
				if _, ok := file.(*os.File); !ok || revision != bundle.Metadata().Revision {
					t.Fatalf("wrong provenance input for %s", name)
				}
				return nil
			})
		}
		got, err := verify(bundle)
		if err != nil || got.Metadata != bundle.Metadata() || got.UIExecutable != bundle.UIExecutable() {
			t.Fatalf("directory differs from archive: %+v, %v", got, err)
		}
		// A self-consistent staging rewrite cannot replace the authenticated bytes.
		name := "START-HERE.md"
		replacement := []byte("modified README")
		if err := dir.WriteFile(name, replacement, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := verify(nil); !errors.Is(err, ErrInvalid) {
			t.Fatal("modified file accepted with old checksum", err)
		}
		sums := bytes.Replace(bundle.files["SHA256SUMS.txt"],
			[]byte(fmt.Sprintf("%x  %s", sha256.Sum256(bundle.files[name]), name)),
			[]byte(fmt.Sprintf("%x  %s", sha256.Sum256(replacement), name)), 1)
		if err := dir.WriteFile("SHA256SUMS.txt", sums, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := verify(nil); err != nil {
			t.Fatal("control: rewritten checksums are internally consistent", err)
		}
		if _, err := verify(bundle); !errors.Is(err, ErrInvalid) {
			t.Fatal("rewritten checksums replaced the signed reference", err)
		}
	}
}
