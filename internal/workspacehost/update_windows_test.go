//go:build windows && desktop

package workspacehost

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/productpanel"
	"github.com/0disoft/krasis/internal/securefs"
	"golang.org/x/sys/windows"
)

func TestUpdatedWorkspaceKeepsManagementWindowWhenAgentStartupIsBusy(t *testing.T) {
	base := t.TempDir()
	revision := "verified-revision"
	startup := productpanel.Startup{Lock: func() (io.Closer, error) { return nil, errors.New("busy") }}
	if err := prepareUpdatedWorkspaceWithRevision(context.Background(), base, "unused", startup, productpanel.WorkspaceUpdateLaunch{Revision: revision}, revision); err != nil {
		t.Fatal("verified replacement UI was lost after agent startup refusal", err)
	}
	if err := prepareUpdatedWorkspaceWithRevision(context.Background(), base, "unused", startup, productpanel.WorkspaceUpdateLaunch{Revision: "different"}, revision); err == nil {
		t.Fatal("mismatched replacement build was shown")
	}
}

func TestUpdatedWorkspaceWritesRecoveryAfterLauncherReleasesPin(t *testing.T) {
	base := t.TempDir()
	if err := appsettings.PauseRecovery(base, true); err != nil {
		t.Fatal(err)
	}
	pin, err := securefs.OpenPinnedReadDirectory(filepath.Join(base, "Krasis"))
	if err != nil {
		t.Fatal(err)
	}
	defer pin.Close()
	if err := appsettings.PauseRecovery(base, false); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("launch pin did not prevent the recovery write: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	parent := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkspaceUpdateParentHelper$")
	parent.Env = append(os.Environ(), "KRASIS_TEST_UPDATE_PARENT=1")
	parent.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	input, err := parent.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- parent.Wait() }()
	defer func() {
		cancel()
		<-exited
	}()

	revision := "verified-revision"
	startup := productpanel.Startup{Lock: func() (io.Closer, error) { return nil, errors.New("busy") }}
	launch := productpanel.WorkspaceUpdateLaunch{Revision: revision, WaitPID: uint32(parent.Process.Pid)}
	result := make(chan error, 1)
	go func() { result <- prepareUpdatedWorkspaceWithRevision(ctx, base, "unused", startup, launch, revision) }()
	select {
	case err := <-result:
		t.Fatalf("replacement did not wait for its launcher: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := pin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := input.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("replacement did not continue after the launcher exited")
	}
	if paused, err := appsettings.RecoveryPaused(base); err != nil || paused {
		t.Fatalf("replacement did not clear recovery pause: paused=%v, error=%v", paused, err)
	}
}

func TestWorkspaceUpdateParentHelper(t *testing.T) {
	if os.Getenv("KRASIS_TEST_UPDATE_PARENT") == "1" {
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUpdateEntryPointsUseOwnedBundleDirectory(t *testing.T) {
	base := t.TempDir()
	if got := updateBundleDirectory(filepath.Join(base, "krasis-control.exe")); got != base {
		t.Fatal(got)
	}
	if got := updateBundleDirectory(filepath.Join(base, "krasis-workspace.exe")); got != filepath.Join(base, "peer-update") {
		t.Fatal(got)
	}
	if got := updateBundleDirectory(filepath.Join(base, "krasis.exe")); got != filepath.Join(base, "peer-update") {
		t.Fatal(got)
	}
	if err := os.WriteFile(filepath.Join(base, "BUILD.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := updateBundleDirectory(filepath.Join(base, "krasis.exe")); got != base {
		t.Fatal(got)
	}
	if err := waitUpdateParent(uint32(os.Getpid())); err == nil {
		t.Fatal("waited on self")
	}
	if err := waitUpdateParent(0); err != nil {
		t.Fatal(err)
	}
}
