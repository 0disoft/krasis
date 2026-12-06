//go:build !windows

package crashguard

import (
	"errors"
	"io"
	"os"
	"os/exec"
)

func configureStdout(command *exec.Cmd) (io.ReadCloser, func(), error) {
	if command.Stdout != nil {
		return nil, nil, errors.New("guard child stdout already configured")
	}
	// StdoutPipe lets Cmd.Wait close the read end as soon as the child
	// exits, even while the protocol owner is reading its final ACK.
	// Keep the reader owned by Process and let the child writer deliver EOF.
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	command.Stdout = writer
	return reader, func() { _ = writer.Close() }, nil
}

func confirmedExitAbort(err error, _ bool) error { return err }

func configureProcess(_ *exec.Cmd) {}

func waitProcess(command *exec.Cmd) error { return command.Wait() }

func configureStderr(command *exec.Cmd, sink *limitedBuffer) (func(), func() error, error) {
	command.Stderr = sink
	return func() {}, func() error { return nil }, nil
}
