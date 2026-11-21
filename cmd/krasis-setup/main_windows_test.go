//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/0disoft/krasis/internal/appinstall"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRemovalStageCleanedAfterLaunchFailure(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMP", temp)
	t.Setenv("TEMP", temp)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	failed := errors.New("worker launch failed")
	var stage string
	err = spawnRemoval(self, true, func(cmd *exec.Cmd) error {
		stage = filepath.Dir(cmd.Path)
		if _, err := os.Stat(cmd.Path); err != nil {
			t.Fatal(err)
		}
		return failed
	})
	if !errors.Is(err, failed) || stage == "" {
		t.Fatalf("spawnRemoval = %v, stage = %q", err, stage)
	}
	if _, err := os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed launch left staged worker: %v", err)
	}
}

func TestRemovalWorkerCleansItsStageAfterExit(t *testing.T) {
	const child = "KRASIS_TEST_REMOVE_WORKER_CLEANUP"
	if os.Getenv(child) == "1" {
		// The generic setup rejects its payload, exercising an early worker
		// exit without touching any real installation.
		var out bytes.Buffer
		if code := run([]string{"--remove-worker", "--parent-pid=1", "--json"}, &out); code != 1 {
			t.Fatalf("run = %d, %s", code, out.String())
		}
		return
	}
	temp := t.TempDir()
	t.Setenv("TMP", temp)
	t.Setenv("TEMP", temp)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	err = spawnRemoval(self, true, func(worker *exec.Cmd) error {
		cmd := exec.Command(worker.Path, "-test.run=^TestRemovalWorkerCleansItsStageAfterExit$")
		cmd.Dir = worker.Dir
		cmd.Env = append(os.Environ(), child+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("worker: %v, %s", err, output)
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			_, err := os.Stat(filepath.Dir(worker.Path))
			if errors.Is(err, os.ErrNotExist) {
				break
			}
			if err != nil || time.Now().After(deadline) {
				t.Fatalf("worker stage remains after exit: %v", err)
			}
			time.Sleep(50 * time.Millisecond)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestGenericSetupCannotInstallOrAcceptCustomPaths(t *testing.T) {
	for _, args := range [][]string{{"--install", "C:\\Windows"}, {"--remove", "--root"}, {"--verify"}} {
		var out bytes.Buffer
		if code := run(append(args, "--json"), &out); code == 0 {
			t.Fatal("unbuilt or unbounded setup accepted", args)
		}
	}
}

func TestSetupFailureJSONKeepsStageAndKnownNativeErrorWithoutPrivateDetails(t *testing.T) {
	_, failed := appinstall.Install(t.TempDir(), "unused.exe", appinstall.Package{})
	for _, native := range []bool{false, true} {
		err := failed
		if native {
			err = errors.Join(err, &os.PathError{Op: "open", Path: `C:\private-user\secret-name.exe`, Err: windows.ERROR_ACCESS_DENIED})
		}
		var out bytes.Buffer
		if code := result(&out, true, "install_failed", err); code != 1 {
			t.Fatal(code)
		}
		var got struct {
			State        string
			InstallStage string
			Win32Error   *uint32
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.State != "install_failed" || got.InstallStage != "preflight" {
			t.Fatal("failure stage lost", out.String(), err)
		}
		if native && (got.Win32Error == nil || *got.Win32Error != 5) || !native && got.Win32Error != nil {
			t.Fatal("native error invented or discarded", out.String())
		}
		if strings.Contains(out.String(), "private-user") || strings.Contains(out.String(), "secret-name") || strings.Contains(out.String(), "invalid application") {
			t.Fatal("raw failure leaked into result", out.String())
		}
	}
	var out bytes.Buffer
	if code := result(&out, true, "installed", nil); code != 0 || strings.Contains(out.String(), "installStage") || strings.Contains(out.String(), "win32Error") {
		t.Fatal("success contains fabricated failure", out.String())
	}
}

func TestSetupKeepsLaunchFailureDistinctFromInstallationAndShutdownFailure(t *testing.T) {
	var out bytes.Buffer
	if code := result(&out, true, "installed_launch_failed", appinstall.ErrInvalid); code != 1 {
		t.Fatal(code)
	}
	var got struct {
		State         string
		Code          int
		ShutdownStage string
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.State != "installed_launch_failed" || got.Code != 1 || got.ShutdownStage != "" {
		t.Fatal(out.String(), err)
	}
}
