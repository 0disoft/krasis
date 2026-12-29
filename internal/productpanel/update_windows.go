//go:build windows

package productpanel

import (
	"context"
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

// ApplyVerifiedReleaseNow keeps the exact staged images pinned from the
// preflight through the pause, claim and process launch. A busy lifecycle
// returns (false, nil), distinct from verification or launch failure.
func (b *DesktopLifecycle) ApplyVerifiedReleaseNow(directory, revision string, generation int, authenticated *updatebundle.Bundle) (bool, error) {
	return b.applyVerifiedRelease(directory, revision, generation, authenticated, true, nil)
}

func (b *DesktopLifecycle) ApplyVerifiedReleaseWhenIdle(directory, revision string, generation int, authenticated *updatebundle.Bundle, onClaim func()) (bool, error) {
	return b.applyVerifiedRelease(directory, revision, generation, authenticated, false, onClaim)
}

// Both paths may preload a waiting process. Only the agent can approve the
// final idle pause, and a rejected attempt must not record an installation.
func (b *DesktopLifecycle) applyVerifiedRelease(directory, revision string, generation int, authenticated *updatebundle.Bundle, explicit bool, onClaim func()) (bool, error) {
	var decision *os.File
	prepare := func(ctx context.Context, command *exec.Cmd, peer BridgePeer) error {
		// WMI launches outside a job cannot inherit our private pipes.
		inJob, err := launchrecord.InJob()
		if err != nil || inJob {
			return err
		}
		decision, err = prepareReplacement(ctx, command, revision, peer, launchrecord.StartIndependent)
		return err
	}
	defer func() {
		if decision != nil {
			decision.Close() // EOF cancels an unclaimed replacement.
		}
	}()
	return b.applyPinnedRelease(directory, revision, generation, localapi.AgentGeneration, authenticated, explicit, prepare, func(command *exec.Cmd, revision string, peer BridgePeer) error {
		if onClaim != nil {
			onClaim()
		}
		if decision == nil {
			return startWorkspaceReplacement(command, revision, peer)
		}
		_, err := decision.Write([]byte{handoffCommit})
		return err
	})
}

func (b *DesktopLifecycle) applyPinnedRelease(directory, revision string, generation, current int, authenticated *updatebundle.Bundle, explicit bool, prepare func(context.Context, *exec.Cmd, BridgePeer) error, start func(*exec.Cmd, string, BridgePeer) error) (bool, error) {
	if authenticated == nil || authenticated.Metadata().Generation != generation || authenticated.Metadata().Revision != revision {
		return false, updatebundle.ErrInvalid
	}
	var applied bool
	err := launchReceivedUpdate(directory, revision, "", current, authenticated, func(command *exec.Cmd) error {
		var launchErr error
		var beforePause func(context.Context, BridgePeer) error
		if prepare != nil {
			beforePause = func(ctx context.Context, peer BridgePeer) error {
				launchErr = prepare(ctx, command, peer)
				return launchErr
			}
		}
		applied = b.applyReleaseWithPause(generation, revision, func(peer BridgePeer) error {
			launchErr = start(command, revision, peer)
			return launchErr
		}, explicit, beforePause)
		return launchErr
	})
	return applied, err
}

func LaunchReleaseWorkspaceUpdate(directory, revision string, authenticated *updatebundle.Bundle, peer BridgePeer) error {
	if authenticated == nil {
		return updatebundle.ErrInvalid
	}
	return launchWorkspaceReplacement(directory, revision, authenticated, peer)
}

func LaunchRequestedWorkspaceUpdate(directory, revision, alias, fingerprint string) error {
	return launchWorkspaceReplacement(directory, revision, nil, BridgePeer{Alias: alias, Fingerprint: fingerprint})
}

func launchWorkspaceReplacement(directory, revision string, authenticated *updatebundle.Bundle, peer BridgePeer) error {
	return launchReceivedUpdate(directory, revision, peer.Alias, localapi.AgentGeneration, authenticated, func(command *exec.Cmd) error {
		return startWorkspaceReplacement(command, revision, peer)
	})
}

func startWorkspaceReplacement(command *exec.Cmd, revision string, peer BridgePeer) error {
	args, err := replacementWorkspaceArgs(revision, strconv.Itoa(os.Getpid()), peer)
	if err != nil {
		return err
	}
	command.Args = append([]string{command.Path}, args...)
	return launchrecord.StartIndependent(command)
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
