//go:build !windows

package crashguard

import (
	"io"
	"os"
	"os/exec"
	"testing"
)

func TestGuardStdoutRetainsAcknowledgmentAfterWait(t *testing.T) {
	command := exec.Command(os.Args[0], "-test.run=^TestGuardStdoutAfterWaitHelper$")
	command.Env = append(os.Environ(), "KRASIS_GUARD_STDOUT_AFTER_WAIT=1")
	reader, started, err := configureStdout(command)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer started()
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	started()
	if err := waitProcess(command); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	if string(data) != "CLOSED" || err != nil {
		t.Fatalf("guard acknowledgment after child exit = %q, %v", data, err)
	}
}

func TestGuardStdoutAfterWaitHelper(t *testing.T) {
	if os.Getenv("KRASIS_GUARD_STDOUT_AFTER_WAIT") != "1" {
		return
	}
	if _, err := io.WriteString(os.Stdout, "CLOSED"); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}
