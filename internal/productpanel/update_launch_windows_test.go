//go:build windows

package productpanel

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/updatebundle"
)

func packagedLaunchBundle(t *testing.T) *updatebundle.Bundle {
	t.Helper()
	source := os.Getenv("KRASIS_UPDATE_SMOKE")
	if source == "" {
		directory := os.Getenv("KRASIS_RELEASE_SMOKE")
		if directory == "" {
			t.Skip("configured packaged check only")
		}
		root, err := os.OpenRoot(directory)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		data, err := updatebundle.Pack(root)
		if err != nil {
			t.Fatal(err)
		}
		bundle, err := updatebundle.Read(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		return bundle
	}
	archive, err := os.Open(filepath.Join(source, "krasis-windows-x64-smoke.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	info, err := archive.Stat()
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := updatebundle.Read(archive, info.Size())
	if err != nil {
		t.Fatal(err)
	}
	return bundle
}

func TestPackagedReceivedUpdateLaunchPreparation(t *testing.T) {
	bundle := packagedLaunchBundle(t)
	appdata := t.TempDir()
	t.Setenv("LOCALAPPDATA", appdata)
	product := filepath.Join(appdata, "Krasis")
	if err := os.Mkdir(product, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := peercredentials.ProtectSecurityDirectory(product); err != nil {
		t.Fatal(err)
	}
	manager, err := peerupdate.Open(product, bundle.Metadata().Generation-1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Error(err)
		}
	})
	parent := filepath.Join(product, "updates")
	root, err := os.OpenRoot(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	id := strings.Repeat("a", 32)
	if err := bundle.Stage(root, id); err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(parent, id)
	executable := filepath.Join(directory, bundle.UIExecutable())
	metadata := bundle.Metadata()
	called := false
	err = launchReceivedUpdate(directory, metadata.Revision, "A", metadata.Generation-1, bundle, func(cmd *exec.Cmd) error {
		called = true
		wantArgs := []string{executable, "--updated-peer", "A", "--expected-build", metadata.Revision}
		if cmd.Path != executable || cmd.Dir != directory || !slices.Equal(cmd.Args, wantArgs) {
			t.Fatalf("incorrect launch command: %v", cmd.Args)
		}
		if file, err := os.OpenFile(executable, os.O_WRONLY, 0); !errors.Is(err, syscall.Errno(32)) {
			if file != nil {
				_ = file.Close()
			}
			t.Fatalf("verified executable was writable at launch: %v", err)
		}
		for _, path := range []string{executable, directory, parent, filepath.Dir(parent)} {
			if err := os.Rename(path, path+".moved"); err == nil {
				t.Fatalf("verified launch path could be renamed: %s", path)
			}
		}
		return nil
	})
	if err != nil || !called {
		t.Fatalf("launch preparation: %v, start=%v", err, called)
	}
	for _, tc := range []struct {
		revision   string
		generation int
	}{
		{strings.Repeat("0", 40), metadata.Generation - 1},
		{metadata.Revision, metadata.Generation},
	} {
		err = launchReceivedUpdate(filepath.Join(parent, id), tc.revision, "A", tc.generation, nil, func(*exec.Cmd) error { t.Fatal("unverified update reached launch"); return nil })
		if err == nil {
			t.Fatal("stale or mismatched update accepted")
		}
	}
	if err := os.WriteFile(filepath.Join(directory, "START-HERE.md"), []byte("tampered"), 0600); err != nil {
		t.Fatal("file pin survived launch", err)
	}
	for _, authenticated := range []*updatebundle.Bundle{nil, bundle} {
		err := launchReceivedUpdate(directory, metadata.Revision, "A", metadata.Generation-1, authenticated, func(*exec.Cmd) error {
			t.Fatal("tampered update reached launch")
			return nil
		})
		if !errors.Is(err, updatebundle.ErrInvalid) {
			t.Fatal("tampered update was not rejected", err)
		}
	}
}
