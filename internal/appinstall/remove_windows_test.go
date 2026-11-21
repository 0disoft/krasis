//go:build windows

package appinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/0disoft/krasis/internal/securefs"
)

func TestCancelledRemovalDoesNotCreateOrChangeProductState(t *testing.T) {
	base := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Remove(ctx, base); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled removal continued", err)
	}
	if _, err := os.Stat(filepath.Join(base, "Krasis")); !os.IsNotExist(err) {
		t.Fatal("cancelled removal created product state", err)
	}
}

func TestRemovalPreservesRetryAfterUnregisterOrSetupDeletionFails(t *testing.T) {
	base := t.TempDir()
	const receipt = "receipt"
	for name, body := range map[string]string{"installation.json": receipt, "krasis-setup.exe": "setup"} {
		if err := os.WriteFile(filepath.Join(base, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := securefs.OpenDirectory(base)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	registered := true
	blocked := errors.New("registry deletion failed")
	unregister := func() error { registered = false; return nil }
	register := func() error { registered = true; return nil }
	assertRetryable := func() {
		t.Helper()
		data, err := read(dir, "installation.json", 8192)
		if err != nil || string(data) != receipt || !registered {
			t.Fatalf("removal retry unavailable: receipt=%q registered=%t err=%v", data, registered, err)
		}
		if _, err := os.Stat(filepath.Join(base, "krasis-setup.exe")); err != nil {
			t.Fatal(err)
		}
	}
	if err := finishRemoval(dir, []byte(receipt), func() error { return blocked }, register); !errors.Is(err, blocked) {
		t.Fatalf("unregister failure = %v", err)
	}
	assertRetryable()

	pin, err := dir.OpenPinnedFile("krasis-setup.exe")
	if err != nil {
		t.Fatal(err)
	}
	err = finishRemoval(dir, []byte(receipt), unregister, register)
	pin.Close()
	if err == nil {
		t.Fatal("pinned setup was removed")
	}
	assertRetryable()

	if err = finishRemoval(dir, []byte(receipt), unregister, register); err != nil || registered {
		t.Fatalf("retry: registered=%t err=%v", registered, err)
	}
	for _, name := range []string{"installation.json", "krasis-setup.exe"} {
		if _, err := os.Stat(filepath.Join(base, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s remains: %v", name, err)
		}
	}
}
