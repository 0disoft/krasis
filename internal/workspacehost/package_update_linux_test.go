//go:build linux && desktop

package workspacehost

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productpanel"
)

func TestDeferredPackageRestartReportsFailureAndDoesNotPauseAgain(t *testing.T) {
	dir := t.TempDir()
	image := func(name string) os.FileInfo {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	running, installed := image("running"), image("installed")
	p := packageUpdate{status: PackageUpdateSnapshot{State: "WAITING_SAFE", Generation: 603}}
	if !p.followReplacement(t.Context(), running, installed, func(_ context.Context, explicit bool) (bool, error) {
		if !explicit {
			t.Fatal("file deferral lost the explicit request")
		}
		return true, nil
	}) || p.status.State != "WAITING_SAFE" {
		t.Fatal("file deferral was reported as a failure")
	}
	if p.followReplacement(t.Context(), running, installed, func(_ context.Context, explicit bool) (bool, error) {
		if !explicit {
			t.Fatal("restart was not the deferred explicit request")
		}
		return false, syscall.ENOEXEC
	}) || p.status != (PackageUpdateSnapshot{State: "FAILED", Generation: 603}) {
		t.Fatalf("failed restart left update queued: %+v", p.status)
	}
	if p.followReplacement(t.Context(), running, installed, func(context.Context, bool) (bool, error) {
		t.Fatal("restarted the same failed package")
		return false, nil
	}) {
		t.Fatal("the failed image is still waiting for restart")
	}
	if !p.followReplacement(t.Context(), running, image("replacement"), func(_ context.Context, explicit bool) (bool, error) {
		if explicit {
			t.Fatal("an old explicit request carried over to a new package")
		}
		return false, nil
	}) {
		t.Fatal("a different package could not attempt an automatic restart")
	}
}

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

func TestPackageRetirementRetriesGuardDrainAndActiveFileTransfer(t *testing.T) {
	const instance = "running-agent-instance"
	const revision = "next-package-revision"
	guard := &packageRetirementStub{test: t, results: []localapi.OperationResult{
		{Status: "REJECTED", Code: "guard_exit_pending"},
		{Status: "COMPLETED", Code: "upgrade_stop_requested"},
	}}
	if !retirePackagedAgent(t.Context(), guard, instance, revision) || len(guard.results) != 0 {
		t.Fatal("guard retirement was not observed")
	}
	files := &packageRetirementStub{test: t, results: []localapi.OperationResult{
		{Status: "REJECTED", Code: "file_transfer_busy"},
		{Status: "COMPLETED", Code: "upgrade_stop_requested"},
	}}
	if !retirePackagedAgent(t.Context(), files, instance, revision) || len(files.results) != 0 {
		t.Fatal("retirement was not retried after the file checkpoint")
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

type idlePackageFixture struct {
	status localapi.Status
	result localapi.OperationResult
	peer   string
}

func (f *idlePackageFixture) Status(context.Context) (localapi.Status, error) { return f.status, nil }
func (f *idlePackageFixture) PauseIdleForMaintenance(_ context.Context, peer string) (localapi.OperationResult, error) {
	f.peer = peer
	if f.result.Code == "disconnected" {
		f.status.State = "LOCAL"
	}
	return f.result, nil
}

func TestBackgroundPackageHandoffNeedsIdleProofAndSavedPair(t *testing.T) {
	orig := appsettings.Resume{Alias: "peer", Fingerprint: strings.Repeat("a", 64)}
	for _, tc := range []struct {
		name, alias, state string
		manual, approve    bool
		call               bool
	}{
		{"idle paired", "peer", "CONNECTED", false, true, true},
		{"busy peer", "peer", "CONNECTED", false, false, true},
		{"different session", "other", "CONNECTED", false, false, false},
		{"not established", "peer", "CONNECTING", false, false, false},
		{"manual stop", "peer", "CONNECTED", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := orig
			v.ManualStop = tc.manual
			c := &idlePackageFixture{
				status: localapi.Status{State: tc.state, PeerAlias: tc.alias, ResumeState: "SAVED"},
				result: localapi.OperationResult{Status: "REJECTED", Code: "idle_maintenance_busy"},
			}
			if tc.approve {
				c.result = localapi.OperationResult{Status: "COMPLETED", Code: "disconnected"}
			}
			replace, paused := prepareIdlePackageHandoff(t.Context(), c, v)
			if replace != tc.approve || paused != tc.approve || (c.peer == orig.Fingerprint) != tc.call {
				t.Fatalf("unexpected result replace=%v paused=%v peer requested=%v", replace, paused, c.peer != "")
			}
		})
	}
}

func TestPackageProgressKeepsScheduledReplacementVisible(t *testing.T) {
	s := WorkspaceService{self: packagedWorkspace}
	if s.PackageUpdateStatus().State == "UNAVAILABLE" {
		t.Skip("APT updates are available only for the amd64 desktop package")
	}
	s.packages.status = PackageUpdateSnapshot{State: "FAILED"}
	// The explicit attempt may end without replacing the running app while
	// the APT watcher still owns the installed package's next safe restart.
	s.scheduledPackagePending.Store(true)
	view := productpanel.BridgeSnapshot{State: "CONNECTED"}
	if got := s.withPackageProgress(view); got.UpdatePhase != "WAITING_SAFE_RESTART" || got.State != "CONNECTED" {
		t.Fatalf("scheduled replacement = %+v", got)
	}
	s.scheduledPackagePending.Store(false)
	if got := s.withPackageProgress(view); got.UpdatePhase != "FAILED" || got.UpdateStage != "" {
		t.Fatalf("failed replacement = %+v", got)
	}
}

func TestPackageCheckStopsBeforeInstallAndHandoff(t *testing.T) {
	for _, tc := range []struct {
		state               string
		candidate, replaced bool
		generation          int
	}{
		{"CURRENT", false, false, 0}, {"AVAILABLE", true, false, 999999}, {"WAITING_SAFE_RESTART", false, true, 0},
	} {
		t.Run(tc.state, func(t *testing.T) {
			s := &WorkspaceService{self: "/proc/self/exe"}
			if tc.replaced {
				s.self = t.TempDir()
			}
			var calls []string
			s.runPackageUpdate(t.Context(), false, func(method string, interactive bool, args ...any) ([]packageEvent, error) {
				calls = append(calls, method)
				if method == "GetUpdates" && tc.candidate {
					return []packageEvent{{ID: "krasis-workspace;0.9.4~preview.g999999-1;amd64;" + krasisAPTOrigin}}, nil
				}
				if method != "GetUpdates" && method != "RefreshCache" {
					t.Fatalf("unexpected transaction %s", method)
				}
				return nil, nil
			})
			if strings.Join(calls, ",") != "RefreshCache,GetUpdates" || s.packages.status != (PackageUpdateSnapshot{State: tc.state, Generation: tc.generation}) || s.scheduledPackagePending.Load() {
				t.Fatalf("calls=%v status=%+v", calls, s.packages.status)
			}
		})
	}
}

func TestPackageCheckPreservesDeferredInstall(t *testing.T) {
	s := &WorkspaceService{self: packagedWorkspace}
	if s.PackageUpdateStatus().State == "UNAVAILABLE" {
		return
	}
	for _, state := range []string{"CHECKING", "INSTALLING", "RESTARTING", "WAITING_SAFE"} {
		s.packages.status = PackageUpdateSnapshot{State: state, Generation: 999999}
		if got := s.CheckPackageUpdate(); got.State != state || got.Generation != 999999 {
			t.Fatalf("replaced pending transaction: %+v", got)
		}
	}
}

func TestPackageCheckDoesNotRearmFailedRestart(t *testing.T) {
	s := &WorkspaceService{self: t.TempDir()}
	disk, err := os.Stat(s.self)
	if err != nil {
		t.Fatal(err)
	}
	s.packages.recordRestartFailure(disk)
	s.runPackageUpdate(t.Context(), false, func(method string, _ bool, _ ...any) ([]packageEvent, error) {
		if method != "GetUpdates" && method != "RefreshCache" {
			t.Fatalf("unexpected transaction %s", method)
		}
		return nil, nil
	})
	if s.packages.status.State != "FAILED" || s.packages.failedRestart != disk {
		t.Fatalf("lost restart failure: %+v", s.packages.status)
	}
}

func TestIdleReceiptMatchesExactInstalledImage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "krasis")
	if err := os.WriteFile(path, []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		t.Fatal(err)
	}
	version := "0.9.4~preview.g641-1"
	receipt := []byte(fmt.Sprintf("krasis-workspace=%s %d %d %d\n", version, st.Dev, st.Ino, st.Ctim.Nano()))
	if !matchesIdleReceipt(version, path, receipt) || matchesIdleReceipt("0.9.4~preview.g641-2", path, receipt) {
		t.Fatal("version mismatch")
	}
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("b"), 0600); err != nil {
		t.Fatal(err)
	}
	if matchesIdleReceipt(version, path, receipt) {
		t.Fatal("different executable credited to timer")
	}
}

func TestManualUpdateDoesNotOverrideAutomaticChannel(t *testing.T) {
	s := &WorkspaceService{self: packagedWorkspace}
	s.packages.status = PackageUpdateSnapshot{State: "AVAILABLE", Generation: 655}
	s.reporter.installed = 653
	for _, candidate := range []int{653, 654, 0} {
		s.reporter.candidate = candidate
		report := s.desktopVersions(t.Context(), false)
		if runtime.GOARCH != "amd64" {
			if report.Channel != "MANUAL" || report.Candidate != 0 {
				t.Fatal(report)
			}
			continue
		}
		if report.Channel != "APT" || report.Installed != 653 || report.Candidate != candidate {
			t.Fatalf("automatic candidate %d replaced by PackageKit: %+v", candidate, report)
		}
	}
}
