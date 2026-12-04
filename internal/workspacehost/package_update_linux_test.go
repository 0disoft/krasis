//go:build linux && desktop

package workspacehost

import (
	"context"
	"testing"

	"github.com/0disoft/krasis/internal/localapi"
)

func TestPackageHandoffWaitsForASettledAgent(t *testing.T) {
	for _, tc := range []struct {
		name           string
		explicit       bool
		states         []string
		pause          localapi.OperationResult
		replace        bool
		paused         bool
		wantPauseCalls int
	}{
		{name: "background keeps active input", states: []string{"CONNECTED"}},
		{name: "idle", states: []string{"LOCAL"}, replace: true},
		{name: "already faulted", states: []string{"FAULTED"}, replace: true},
		{name: "clean pause", explicit: true, states: []string{"CONNECTED", "LOCAL"},
			pause: localapi.OperationResult{Status: "COMPLETED", Code: "disconnected"}, replace: true, paused: true, wantPauseCalls: 1},
		{name: "capture cleanup fault", explicit: true, states: []string{"CONNECTED", "FAULTED"},
			pause: localapi.OperationResult{Status: "FAILED", Code: "session_failed"}, replace: true, wantPauseCalls: 1},
		{name: "cleanup still running", explicit: true, states: []string{"CONNECTED", "DISCONNECTING"},
			pause: localapi.OperationResult{Status: "FAILED", Code: "session_failed"}, wantPauseCalls: 1},
		{name: "unrelated refusal", explicit: true, states: []string{"CONNECTED"},
			pause: localapi.OperationResult{Status: "REJECTED", Code: "update_apply_in_progress"}, wantPauseCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &packageSessionStub{states: tc.states, pause: tc.pause}
			replace, paused := preparePackageHandoff(t.Context(), client, tc.explicit)
			if replace != tc.replace || paused != tc.paused || client.pauseCalls != tc.wantPauseCalls || len(client.states) != 0 {
				t.Fatalf("replace=%v paused=%v pauseCalls=%d unread=%v", replace, paused, client.pauseCalls, client.states)
			}
		})
	}
}

type packageSessionStub struct {
	states     []string
	pause      localapi.OperationResult
	pauseCalls int
}

func (stub *packageSessionStub) Status(context.Context) (localapi.Status, error) {
	state := stub.states[0]
	stub.states = stub.states[1:]
	return localapi.Status{State: state}, nil
}

func (stub *packageSessionStub) PauseForMaintenance(context.Context) (localapi.OperationResult, error) {
	stub.pauseCalls++
	return stub.pause, nil
}

func TestPackageRetirementRetriesOnlyGuardDrain(t *testing.T) {
	const instance = "running-agent-instance"
	const revision = "next-package-revision"
	guard := &packageRetirementStub{test: t, results: []localapi.OperationResult{
		{Status: "REJECTED", Code: "guard_exit_pending"},
		{Status: "COMPLETED", Code: "upgrade_stop_requested"},
	}}
	if !retirePackagedAgent(t.Context(), guard, instance, revision) || len(guard.results) != 0 {
		t.Fatal("guard retirement was not observed")
	}
	active := &packageRetirementStub{test: t, results: []localapi.OperationResult{
		{Status: "REJECTED", Code: "active_session_requires_disconnect"},
	}}
	if retirePackagedAgent(t.Context(), active, instance, revision) || len(active.results) != 0 {
		t.Fatal("an active session was accepted for replacement")
	}
}

type packageRetirementStub struct {
	test    *testing.T
	results []localapi.OperationResult
}

func (stub *packageRetirementStub) StopForUpgrade(_ context.Context, instance string, generation int, revision string) (localapi.OperationResult, error) {
	stub.test.Helper()
	if instance != "running-agent-instance" || generation != localapi.AgentGeneration || revision != "next-package-revision" || len(stub.results) == 0 {
		stub.test.Fatalf("unexpected retirement request for %q, g%d, %q", instance, generation, revision)
	}
	result := stub.results[0]
	stub.results = stub.results[1:]
	return result, nil
}
