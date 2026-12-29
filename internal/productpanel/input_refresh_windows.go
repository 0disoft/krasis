//go:build windows

package productpanel

import (
	"context"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/0disoft/krasis/internal/inputworker"
	"github.com/0disoft/krasis/internal/logindiag"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/securefs"
	"golang.org/x/sys/windows"
)

func newInputRefresh(base, revision string, proof, installer *startupAgentProof) *inputRefresh {
	observe := func(state, stage string, cause error) string {
		var health *inputworker.InstallationHealthError
		if errors.As(cause, &health) {
			stage = health.Stage
		}
		native := logindiag.New("prepare", 3, cause)
		_ = productlog.SaveInputHealth(os.Getenv("LOCALAPPDATA"), productlog.InputHealthSummary{Time: time.Now().UTC().Format(time.RFC3339Nano), State: state, Stage: stage, Win32Error: native.Win32Error, Win32Known: native.Win32Known})
		return state
	}
	serviceFailure := func(err error) string {
		var health *inputworker.InstallationHealthError
		if errors.As(err, &health) {
			if health.RecoveryRequired {
				return observe("SERVICE_RECOVERY_REQUIRED", health.Stage, err)
			}
			if health.Stopped {
				return observe("SERVICE_STOPPED", health.Stage, err)
			}
		}
		return observe("UNKNOWN", "agent_launch", err)
	}
	inspect := func() string {
		if running, err := inputworker.InstallationRefreshRunning(); err != nil {
			return observe("UNKNOWN", "transaction", err)
		} else if running {
			return observe("PENDING", "transaction", nil)
		}
		root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
		if err != nil {
			return observe("UNKNOWN", "installation", err)
		}
		if _, err := os.Lstat(filepath.Join(root, "Krasis", "Input")); errors.Is(err, os.ErrNotExist) {
			return observe("NOT_INSTALLED", "installation", err)
		} else if err != nil {
			return observe("UNKNOWN", "installation", err)
		}
		file, err := os.Open(filepath.Join(base, "krasis-agent.exe"))
		if err != nil {
			return observe("UNKNOWN", "bundle_read", err)
		}
		expected, hashErr := proof.hash(file)
		if err := errors.Join(hashErr, file.Close()); err != nil {
			return observe("UNKNOWN", "bundle_read", err)
		}
		match, err := inputworker.InspectInstallationHealth(expected)
		if err != nil {
			return serviceFailure(err)
		}
		if match {
			return observe("READY", "complete", nil)
		}
		return observe("UPDATE_REQUIRED", "installation", nil)
	}
	return &inputRefresh{inspect: inspect, run: func(ctx context.Context) error {
		productlog.UpdateEvent(ctx, "update_installer_check")
		err := runPinnedInputInstaller(ctx, base, revision, "--install", proof, installer)
		productlog.UpdateEvent(ctx, "update_installer_returned")
		return err
	}, repair: func(ctx context.Context) error {
		return runInputInstallerMode(ctx, base, revision, "--repair")
	}}
}

// Keep the directory and executable pinned against writes/replacement across
// the consent prompt. Checksums are integrity checks, not publisher signatures.
func pinRefreshFile(path string, directory bool) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, ErrInputRefreshFailed
	}
	flags, sharing := uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT), uint32(windows.FILE_SHARE_READ)
	if directory {
		flags |= windows.FILE_FLAG_BACKUP_SEMANTICS
		sharing |= windows.FILE_SHARE_WRITE
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, sharing, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return nil, ErrInputRefreshFailed
	}
	f := os.NewFile(uintptr(handle), "input-refresh-pin")
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(handle, &info) != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		(info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory || !directory && info.NumberOfLinks != 1 {
		f.Close()
		return nil, ErrInputRefreshFailed
	}
	return f, nil
}

func runInputInstaller(ctx context.Context, base, revision string) error {
	return runInputInstallerAction(ctx, base, revision, false)
}

// RemoveProtectedInput reuses the same pinned, revision-verified local installer
// and attended Windows consent. Only its fixed remove action is exposed.
func RemoveProtectedInput(ctx context.Context, base, revision string) error {
	return runInputInstallerAction(ctx, base, revision, true)
}
func runInputInstallerAction(ctx context.Context, base, revision string, remove bool) error {
	action := "--install"
	if remove {
		action = "--remove"
	}
	return runInputInstallerMode(ctx, base, revision, action)
}

func runInputInstallerMode(ctx context.Context, base, revision, action string) error {
	return runPinnedInputInstaller(ctx, base, revision, action, nil, nil)
}

func runPinnedInputInstaller(ctx context.Context, base, revision, action string, proof, installer *startupAgentProof) error {
	if action != "--install" && action != "--remove" && action != "--repair" {
		return ErrInputRefreshFailed
	}
	if ctx.Err() != nil || len(revision) != 40 {
		return ErrInputRefreshFailed
	}
	guard, err := securefs.OpenReadDirectory(base)
	if err != nil {
		return ErrInputRefreshFailed
	}
	defer guard.Close()
	dir, err := pinRefreshFile(base, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	manifest, err := guard.Open("SHA256SUMS.txt")
	if err != nil {
		return ErrInputRefreshFailed
	}
	data, err := io.ReadAll(io.LimitReader(manifest, 8193))
	manifest.Close()
	if err != nil || len(data) > 8192 {
		return ErrInputRefreshFailed
	}
	var pins []*os.File
	defer func() {
		for _, f := range pins {
			f.Close()
		}
	}()
	for _, name := range []string{"krasis-agent.exe", "krasis-install.exe"} {
		want, count := "", 0
		for _, line := range strings.Split(string(data), "\n") {
			parts := strings.SplitN(strings.TrimSuffix(line, "\r"), "  ", 2)
			if len(parts) == 2 && parts[1] == name {
				want = parts[0]
				count++
			}
		}
		if count != 1 || len(want) != 64 {
			return ErrInputRefreshFailed
		}
		f, err := pinRefreshFile(filepath.Join(base, name), false)
		if err != nil {
			return err
		}
		pins = append(pins, f)
		info, err := f.Stat()
		if err != nil || info.Size() > 64<<20 {
			return ErrInputRefreshFailed
		}
		image := installer
		if name == "krasis-agent.exe" {
			image = proof
		}
		hash, err := image.hash(f)
		if err != nil || hex.EncodeToString(hash[:]) != want {
			return ErrInputRefreshFailed
		}
		build, err := buildinfo.Read(f)
		if err != nil || build.Path != "github.com/0disoft/krasis/cmd/"+strings.TrimSuffix(name, ".exe") {
			return ErrInputRefreshFailed
		}
		matched := false
		for _, setting := range build.Settings {
			if setting.Key == "vcs.revision" {
				matched = setting.Value == revision
			}
			if setting.Key == "vcs.modified" && setting.Value != "false" {
				return ErrInputRefreshFailed
			}
		}
		if !matched {
			return ErrInputRefreshFailed
		}
	}
	return elevateInputInstallerMode(ctx, filepath.Join(base, "krasis-install.exe"), base, action)
}

type shellExecuteInfo struct {
	Size, Mask                        uint32
	Window                            uintptr
	Verb, File, Parameters, Directory *uint16
	Show                              int32
	Instance, IDList                  uintptr
	Class                             *uint16
	ClassKey                          uintptr
	HotKey                            uint32
	Icon                              uintptr
	Process                           windows.Handle
}

func elevateInputInstaller(ctx context.Context, path, directory string) error {
	return elevateInputInstallerAction(ctx, path, directory, false)
}
func elevateInputInstallerAction(ctx context.Context, path, directory string, remove bool) error {
	action := "--install"
	if remove {
		action = "--remove"
	}
	return elevateInputInstallerMode(ctx, path, directory, action)
}

func elevateInputInstallerMode(ctx context.Context, path, directory, action string) error {
	if action != "--install" && action != "--remove" && action != "--repair" {
		return ErrInputRefreshFailed
	}
	if ctx.Err() != nil {
		return ErrInputRefreshFailed
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err != nil && !errors.Is(err, syscall.Errno(1)) {
		return ErrInputRefreshFailed
	}
	defer windows.CoUninitialize()
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(path)
	args, _ := windows.UTF16PtrFromString(action)
	dir, _ := windows.UTF16PtrFromString(directory)
	// Keep attended UAC consent, but do not expose the console of the local
	// installer. Console Quick Edit can suspend its final JSON write after the
	// transaction completes, leaving the caller with an uncertain timeout.
	info := shellExecuteInfo{Mask: 0x40 | 0x100 | 0x400, Verb: verb, File: file, Parameters: args, Directory: dir, Show: windows.SW_HIDE}
	info.Size = uint32(unsafe.Sizeof(info))
	productlog.UpdateEvent(ctx, "update_elevation_requested")
	ok, _, callErr := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		if errors.Is(callErr, windows.ERROR_CANCELLED) {
			return ErrInputRefreshCancelled
		}
		return ErrInputRefreshFailed
	}
	if info.Process == 0 {
		return ErrInputRefreshPending
	}
	productlog.UpdateEvent(ctx, "update_installer_launched")
	defer windows.CloseHandle(info.Process)
	// Once started, cancellation cannot justify racing an unfinished transaction.
	// Never kill the installer, delete its journal or start another instance.
	deadline := time.Now().Add(150 * time.Second)
	for time.Now().Before(deadline) {
		result, err := windows.WaitForSingleObject(info.Process, 250)
		if err != nil {
			return ErrInputRefreshPending
		}
		if result == windows.WAIT_OBJECT_0 {
			var code uint32
			if windows.GetExitCodeProcess(info.Process, &code) != nil {
				return ErrInputRefreshPending
			}
			if code != 0 {
				return ErrInputRefreshFailed
			}
			return nil
		}
		if result != uint32(windows.WAIT_TIMEOUT) {
			return ErrInputRefreshPending
		}
	}
	return ErrInputRefreshPending
}
