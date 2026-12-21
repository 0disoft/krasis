//go:build linux || windows

package residentagent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// Deliberately exit before cleanup. Only use a fresh test-owned directory.
func TestPairReceiverCrash(t *testing.T) {
	if base := os.Getenv("KRASIS_TEST_PAIR_RECEIVER_CRASH"); base != "" {
		j, err := appsettings.OpenPairJournal(base)
		if err != nil {
			t.Fatal(err)
		}
		if err = j.Reserve(j.State().Floor+1, false); err != nil {
			t.Fatal(err)
		}
		os.Exit(42)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a, b := pairNodes(t, ctx)
	runPair(t, ctx, a, b, "clean")
	base := b.operations.localAppData
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPairReceiverCrash$")
	cmd.Env = append(os.Environ(), "KRASIS_TEST_PAIR_RECEIVER_CRASH="+base)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatal(err, string(out))
	}
	state := pairState(t, b)
	if !state.Outstanding || state.Sending || state.Floor != 3 || appsettings.LegacyInputAllowed(base) {
		t.Fatal("failed to fence uncertain receiver")
	}
	runPair(t, ctx, a, b, "reject")
	if state := b.operations.Migration(ctx, v1.Request{Action: "pair-status"}); state.Code != "pair_release_pending" {
		t.Fatal(state.Code)
	}
}
