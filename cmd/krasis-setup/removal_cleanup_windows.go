//go:build windows

package main

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"

	"github.com/0disoft/krasis/internal/securefs"
	"golang.org/x/sys/windows"
)

const removalStagePrefix = "Krasis-uninstall-"

func cleanupRunningRemovalWorker() {
	self, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Base(self), "krasis-setup.exe") {
		return
	}
	stage := filepath.Dir(self)
	temp, err := filepath.Abs(os.TempDir())
	if err != nil || !strings.EqualFold(filepath.Dir(stage), temp) {
		return
	}
	suffix, ok := strings.CutPrefix(filepath.Base(stage), removalStagePrefix)
	if !ok || suffix == "" || strings.Trim(suffix, "0123456789") != "" {
		return
	}
	_ = startRemovalCleanup(stage, os.Getpid())
}

// The worker's own image can deny deletion while it is mapped. Use an
// child process that waits for retirement and removes exactly two paths.
const removalCleanupScript = `
$ErrorActionPreference = 'Stop'
$stage = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('%s'))
$image = [IO.Path]::Combine($stage, 'krasis-setup.exe')
$worker = Get-Process -Id %d -ErrorAction SilentlyContinue
if ($null -ne $worker -and -not $worker.WaitForExit(10000)) { exit 1 }
for ($attempt = 0; $attempt -lt 20; $attempt++) {
    try {
        if (-not [IO.Directory]::Exists($stage)) { exit 0 }
        if ([IO.File]::GetAttributes($stage) -band [IO.FileAttributes]::ReparsePoint) { exit 1 }
        if ([IO.File]::Exists($image) -and ([IO.File]::GetAttributes($image) -band [IO.FileAttributes]::ReparsePoint)) { exit 1 }
        [IO.File]::Delete($image)
        [IO.Directory]::Delete($stage)
        exit 0
    } catch [IO.IOException], [UnauthorizedAccessException] {
        Start-Sleep -Milliseconds 100
    }
}
exit 1
`

func startRemovalCleanup(stage string, workerPID int) error {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	script := fmt.Sprintf(removalCleanupScript, base64.StdEncoding.EncodeToString([]byte(stage)), workerPID)
	units := utf16.Encode([]rune(script))
	encoded := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(encoded[i*2:], unit)
	}
	powershell := filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe")
	command := exec.Command(powershell, "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(encoded))
	command.Dir = system
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	// The removal worker has already been launched independently. Keep its
	// cleanup child in the same job and user context.
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

func cleanupRemovalStage(path string) error {
	dir, err := securefs.OpenDirectory(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	// Launch did not complete. Remove only the known file and empty dir.
	if err := dir.Remove("krasis-setup.exe"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return dir.RemoveSelf()
}
