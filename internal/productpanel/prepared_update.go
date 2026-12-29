package productpanel

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"time"
)

const (
	PrepareUpdateArgument = "--prepare-update"
	handoffReady          = 'R'
	handoffCommit         = 'G'
)

var errHandoff = errors.New("workspace update handoff cancelled")

func waitHandoff(ctx context.Context, input io.Reader, want byte) error {
	result := make(chan error, 1)
	go func() {
		var b [1]byte
		_, err := io.ReadFull(input, b[:])
		if err == nil && b[0] != want {
			err = errHandoff
		}
		result <- err
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-result:
		return err
	}
}

// The verified process can load while the old agent still owns the link.
// Only the lifecycle holding the release claim may send the commit byte.
func prepareReplacement(ctx context.Context, cmd *exec.Cmd, revision string, peer BridgePeer, start func(*exec.Cmd) error) (*os.File, error) {
	args, err := replacementWorkspaceArgs(revision, strconv.Itoa(os.Getpid()), peer)
	if err != nil {
		return nil, err
	}
	input, decision, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	ready, output, err := os.Pipe()
	if err != nil {
		input.Close()
		decision.Close()
		return nil, err
	}
	defer ready.Close()
	cmd.Args = append([]string{cmd.Path, PrepareUpdateArgument}, args...)
	cmd.Stdin, cmd.Stdout = input, output
	err = start(cmd)
	input.Close()
	output.Close()
	if err == nil {
		err = waitHandoff(ctx, ready, handoffReady)
	}
	if err != nil {
		decision.Close()
		return nil, err
	}
	return decision, nil
}

// WithPreparedUpdate keeps the verified files pinned across the decision
// and the first Ensure only. Later starts must acquire their own pins.
func (s Startup) WithPreparedUpdate(ctx context.Context, v WorkspaceUpdateLaunch, input io.Reader, output io.Writer, apply func(Startup) error) error {
	if v.Revision == "" || v.Revision != s.Revision || v.WaitPID == 0 || !validBridgePeer(v.Alias, v.Fingerprint) || s.pinStart == nil {
		return errHandoff
	}
	start, release, err := s.pinStart(v.Fingerprint)
	if err != nil {
		return err
	}
	defer release()
	// Hash the optional installer while the outgoing agent still owns input.
	// A failed pre-read leaves the normal verified installer path intact.
	if s.prepareInstaller != nil {
		if closeInstaller := s.prepareInstaller(); closeInstaller != nil {
			defer closeInstaller()
		}
	}
	if _, err = output.Write([]byte{handoffReady}); err != nil {
		return err
	}
	wait, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err = waitHandoff(wait, input, handoffCommit); err != nil {
		return err
	}
	s.pinStart = func(peer string) (func() error, func(), error) {
		if peer != v.Fingerprint {
			return nil, nil, errHandoff
		}
		return start, func() {}, nil
	}
	return apply(s)
}
