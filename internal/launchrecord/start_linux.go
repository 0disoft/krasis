//go:build linux

package launchrecord

import (
	"errors"
	"os/exec"
	"path/filepath"
)

var ErrUnsupported = errors.New("Windows login and service recovery are unsupported on Linux")

const PeerOpenArgument = "--peer-open"

func Start(path string) error { return startWithArgs(path) }

func StartPeerUI(path string) error { return startWithArgs(path, PeerOpenArgument) }

func startWithArgs(path string, args ...string) error {
	command := exec.Command(path, args...)
	command.Dir = filepath.Dir(path)
	return StartIndependent(command)
}

func StartAtLogin(string) error          { return ErrUnsupported }
func StartRecovery(string, string) error { return ErrUnsupported }
func StartAfterInstall(string) error     { return ErrUnsupported }
