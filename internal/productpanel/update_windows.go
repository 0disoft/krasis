//go:build windows

package productpanel

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/0disoft/krasis/internal/launchrecord"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
	"github.com/0disoft/krasis/internal/updatebundle"
)

func LaunchReceivedWorkspaceUpdate(directory, revision, alias string) error {
	return launchReceivedUpdate(directory, revision, alias, localapi.AgentGeneration, nil, func(command *exec.Cmd) error {
		command.Args = append(command.Args, "--wait-pid", strconv.Itoa(os.Getpid()))
		return launchrecord.StartIndependent(command)
	})
}

func LaunchReleaseWorkspaceUpdate(directory, revision string, authenticated *updatebundle.Bundle) error {
	if authenticated == nil {
		return updatebundle.ErrInvalid
	}
	return launchWorkspaceReplacement(directory, revision, authenticated)
}

func launchWorkspaceReplacement(directory, revision string, authenticated *updatebundle.Bundle) error {
	return launchReceivedUpdate(directory, revision, "", localapi.AgentGeneration, authenticated, func(command *exec.Cmd) error {
		command.Args = []string{command.Path, "--release-build", revision, "--wait-pid", strconv.Itoa(os.Getpid())}
		return launchrecord.StartIndependent(command)
	})
}

func LaunchRequestedWorkspaceUpdate(directory, revision, alias, fingerprint string) error {
	if alias == "" {
		return launchWorkspaceReplacement(directory, revision, nil)
	}
	return launchReceivedUpdate(directory, revision, alias, localapi.AgentGeneration, nil, func(command *exec.Cmd) error {
		command.Args = append(command.Args, "--wait-pid", strconv.Itoa(os.Getpid()), "--peer-fingerprint", fingerprint)
		if _, err := ParseWorkspaceUpdateLaunch(command.Args[1:]); err != nil {
			return err
		}
		return launchrecord.StartIndependent(command)
	})
}

func LaunchReceivedUpdate(directory, revision, alias string) error {
	return launchReceivedUpdate(directory, revision, alias, localapi.AgentGeneration, nil, func(command *exec.Cmd) error {
		return launchrecord.StartIndependent(command)
	})
}

func launchReceivedUpdate(directory, revision, alias string, generation int, authenticated *updatebundle.Bundle, start func(*exec.Cmd) error) error {
	parent := filepath.Join(os.Getenv("LOCALAPPDATA"), "Krasis", "updates")
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return err
	}
	id := filepath.Base(absolute)
	if filepath.Dir(absolute) != parent || len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" {
		return errors.New("invalid staged update path")
	}
	product, err := securefs.OpenPinnedReadDirectory(filepath.Dir(parent))
	if err != nil {
		return err
	}
	defer product.Close()
	updates, err := securefs.OpenPinnedReadDirectory(parent)
	if err != nil {
		return err
	}
	defer updates.Close()
	if err := peercredentials.ValidateSecurityDirectoryHandle(updates.Handle()); err != nil {
		return err
	}
	guard, err := securefs.OpenPinnedReadDirectory(absolute)
	if err != nil {
		return err
	}
	defer guard.Close()
	var pins []*os.File
	defer func() {
		for _, file := range pins {
			_ = file.Close()
		}
	}()
	bundle, err := updatebundle.VerifyDirectory(func(name string) (*os.File, error) {
		file, err := guard.OpenPinnedFile(name)
		if err == nil {
			pins = append(pins, file)
		}
		return file, err
	}, authenticated)
	if err != nil {
		return err
	}
	if bundle.Revision != revision || bundle.Generation <= generation {
		return errors.New("stale update")
	}
	command := exec.Command(filepath.Join(absolute, bundle.UIExecutable), "--updated-peer", alias, "--expected-build", revision)
	command.Dir = absolute
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	for _, key := range []string{"SystemRoot", "WINDIR", "LOCALAPPDATA", "TEMP", "TMP", "USERPROFILE"} {
		if value, ok := os.LookupEnv(key); ok {
			command.Env = append(command.Env, key+"="+value)
		}
	}
	return start(command)
}
