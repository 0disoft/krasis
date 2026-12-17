package productcli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/productlog"
)

func TestRecoveryStatusHumanOutput(t *testing.T) {
	base := t.TempDir()
	check := func(t *testing.T, wantCode string, fields ...string) {
		t.Helper()
		var human, raw, stderr bytes.Buffer
		if exit := Run(t.Context(), []string{"app", "recovery-status"}, &human, &stderr, base); exit != ExitOK {
			t.Fatalf("human exit %d: %s", exit, stderr.String())
		}
		if exit := Run(t.Context(), []string{"app", "recovery-status", "--json"}, &raw, &stderr, base); exit != ExitOK {
			t.Fatalf("JSON exit %d: %s", exit, stderr.String())
		}
		var result recoveryStatusResult
		if err := json.Unmarshal(raw.Bytes(), &result); err != nil || result.Schema != "krasis.cli.recovery-status/v1" || result.Code != wantCode || result.Task == "" {
			t.Fatalf("invalid JSON result %s: %v", raw.String(), err)
		}
		for _, field := range append(fields, result.Task, wantCode) {
			if !strings.Contains(human.String(), field) {
				t.Fatalf("missing %q in human output %q", field, human.String())
			}
		}
	}
	t.Run("empty", func(t *testing.T) { check(t, "not_recorded") })
	t.Run("recorded", func(t *testing.T) {
		failure := productlog.RecoverySummary{Time: "2026-10-07T00:00:00Z", Code: "agent_faulted", AgentState: "FAULTED", Generation: 633}
		last := productlog.RecoverySummary{Time: "2026-10-07T00:01:00Z", Code: "agent_present", AgentState: "CONNECTED", Generation: 634}
		for _, receipt := range []productlog.RecoverySummary{failure, last} {
			if err := productlog.SaveRecovery(base, receipt); err != nil {
				t.Fatal(err)
			}
		}
		check(t, "recorded", last.Time, last.Code, last.AgentState, "g634", failure.Time, failure.Code, "g633")
	})
}

func TestRecoveryStatusRejectsControlDirWithUsage(t *testing.T) {
	base := t.TempDir()
	for _, args := range [][]string{
		{"app", "recovery-status", "--control-dir", base},
		{"--json", "app", "recovery-status", "--control-dir", base},
	} {
		var stdout, stderr bytes.Buffer
		exit := Run(t.Context(), args, &stdout, &stderr, base)
		if exit != ExitUsage || stdout.Len() != 0 || !strings.Contains(stderr.String(), "app recovery-status does not use --control-dir") || !strings.Contains(stderr.String(), "usage: krasis-cli") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, exit, stdout.String(), stderr.String())
		}
	}
}
