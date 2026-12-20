//go:build linux && desktop

package workspacehost

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/buildinfo"
	"github.com/0disoft/krasis/internal/launcher"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/productpanel"
	"github.com/godbus/dbus/v5"
)

const packagedWorkspace = "/usr/lib/krasis/krasis"

type PackageUpdateSnapshot struct {
	State      string `json:"state"`
	Generation int    `json:"generation"`
}

type packageUpdate struct {
	approval      atomic.Bool
	mu            sync.Mutex
	status        PackageUpdateSnapshot
	failedRestart os.FileInfo
}

func (s *WorkspaceService) PackageUpdateStatus() PackageUpdateSnapshot {
	s.packages.mu.Lock()
	defer s.packages.mu.Unlock()
	if s.self != packagedWorkspace || runtime.GOARCH != "amd64" {
		return PackageUpdateSnapshot{State: "UNAVAILABLE"}
	}
	if s.packages.status.State == "" {
		return PackageUpdateSnapshot{State: "IDLE"}
	}
	return s.packages.status
}

func (s *WorkspaceService) desktopVersions(ctx context.Context, refresh bool) peerupdate.DesktopUpdate {
	if s.PackageUpdateStatus().State == "UNAVAILABLE" {
		return peerupdate.DesktopUpdate{Channel: "MANUAL"}
	}
	return s.reporter.aptVersions(ctx, refresh)
}

// The renderer supplies neither package IDs nor the version, path or flags.
func (s *WorkspaceService) StartPackageUpdate() PackageUpdateSnapshot {
	return s.requestPackageUpdate(true)
}

// CheckPackageUpdate refreshes metadata only. It cannot request an input pause.
func (s *WorkspaceService) CheckPackageUpdate() PackageUpdateSnapshot {
	return s.requestPackageUpdate(false)
}

func (s *WorkspaceService) requestPackageUpdate(install bool) PackageUpdateSnapshot {
	s.packages.mu.Lock()
	defer s.packages.mu.Unlock()
	if s.self != packagedWorkspace || runtime.GOARCH != "amd64" {
		return PackageUpdateSnapshot{State: "UNAVAILABLE"}
	}
	switch s.packages.status.State {
	case "CHECKING", "INSTALLING", "RESTARTING", "WAITING_SAFE":
		return s.packages.status
	}
	if install {
		s.packages.failedRestart = nil
	}
	s.packages.status = PackageUpdateSnapshot{State: "CHECKING"}
	go s.updatePackage(install)
	return s.packages.status
}

func (s *WorkspaceService) setPackageUpdate(state string, generation int) {
	s.packages.mu.Lock()
	s.packages.status = PackageUpdateSnapshot{State: state, Generation: generation}
	s.packages.mu.Unlock()
	s.notifyUpdateChanged()
}

func (s *WorkspaceService) updatePackage(install bool) {
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Minute)
	defer cancel()
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		s.setPackageUpdate("FAILED", 0)
		return
	}
	defer bus.Close()
	s.runPackageUpdate(ctx, install, func(method string, interactive bool, args ...any) ([]packageEvent, error) {
		if interactive {
			return observedPackageKitTransaction(ctx, bus, method, true, s.packages.approval.Store, args...)
		}
		return packageKitTransaction(ctx, bus, method, false, args...)
	})
}

func (s *WorkspaceService) runPackageUpdate(ctx context.Context, install bool, transaction func(string, bool, ...any) ([]packageEvent, error)) {
	generation := 0
	fail := func() {
		if install && generation > 0 {
			_ = appsettings.UpdateResult(s.base, generation, "FAILED", true, time.Now())
		}
		s.setPackageUpdate("FAILED", generation)
	}
	running, err := os.Stat("/proc/self/exe")
	if err != nil {
		fail()
		return
	}
	if _, err = transaction("RefreshCache", true, true); err != nil {
		fail()
		return
	}
	packages, err := transaction("GetUpdates", false, uint64(0))
	if err != nil {
		fail()
		return
	}
	id, generation, err := krasisAPTCandidate(packages, localapi.AgentGeneration)
	if err != nil {
		fail()
		return
	}
	if !install {
		disk, err := os.Stat(s.self)
		switch {
		case err != nil:
			fail()
		case !os.SameFile(running, disk):
			// A check must not clear the failed-restart fence or promise a retry.
			s.packages.mu.Lock()
			if s.packages.failedRestart != nil && os.SameFile(s.packages.failedRestart, disk) {
				s.packages.status = PackageUpdateSnapshot{State: "FAILED"}
			} else {
				s.packages.status = PackageUpdateSnapshot{State: "WAITING_SAFE_RESTART"}
			}
			s.packages.mu.Unlock()
		case id != "":
			s.setPackageUpdate("AVAILABLE", generation)
		default:
			s.setPackageUpdate("CURRENT", 0)
		}
		return
	}
	if id != "" {
		_ = appsettings.StartUpdate(s.base, localapi.AgentGeneration, generation, "MANUAL", "NOW")
		simulated, err := transaction("UpdatePackages", false, pkOnlyTrusted|pkSimulate, []string{id})
		if err != nil || !krasisOnlyUpgrade(simulated, id) {
			fail()
			return
		}
		s.setPackageUpdate("INSTALLING", generation)
		if _, err = transaction("UpdatePackages", true, pkOnlyTrusted, []string{id}); err != nil {
			// A lost final reply is ambiguous. Read dpkg once without requesting
			// another install. The binary replacement check below still applies.
			verify, stop := context.WithTimeout(s.ctx, 3*time.Second)
			version := installedPackageVersion(verify)
			stop()
			if !packageInstalled(id, version) || s.ctx.Err() != nil {
				fail()
				return
			}
		}
	}
	installed, err := os.Stat(packagedWorkspace)
	if err != nil {
		fail()
		return
	}
	if os.SameFile(running, installed) {
		if id == "" {
			s.setPackageUpdate("CURRENT", 0)
		} else {
			fail()
		}
		return
	}
	s.scheduledPackagePending.Store(true)
	s.setPackageUpdate("RESTARTING", generation)
	waitingForFiles, err := s.restartPackagedWorkspace(ctx, true)
	if err != nil {
		s.packages.mu.Lock()
		s.packages.recordRestartFailure(installed)
		s.scheduledPackagePending.Store(false)
		s.packages.mu.Unlock()
		return
	}
	if waitingForFiles {
		s.setPackageUpdate("WAITING_SAFE", generation)
		return
	}
	fail()
}

func activePackageSession(state string) bool {
	return state == "CONNECTED" || state == "CONNECTING" || state == "RECONNECTING"
}

// A successful exec does not return. A true result requests another attempt
// once file maintenance is available. An error means replacement was tried.
func (s *WorkspaceService) restartPackagedWorkspace(ctx context.Context, explicit bool) (bool, error) {
	c, err := localapi.OpenClient(s.control)
	if err != nil {
		return false, nil
	}
	pairing := s.pairs.Status()
	if pairing.Job != "" || !explicit && pairing.Code != "ok" {
		return false, nil
	}
	if !c.DeviceFilesReadyForMaintenance(ctx) {
		return true, nil
	}
	// An externally replaced image proves neither a timer nor a manual apt invocation.
	version := installedPackageVersion(ctx)
	generation := packageGeneration(version)
	if generation > localapi.AgentGeneration {
		check, install := "UNKNOWN", "PACKAGE"
		if receipt, err := os.ReadFile("/var/cache/krasis-update/last-idle"); err == nil && matchesIdleReceipt(version, packagedWorkspace, receipt) {
			check, install = "AUTO", "IDLE"
		}
		_ = appsettings.StartUpdate(s.base, localapi.AgentGeneration, generation, check, install)
	}
	replace, paused := preparePackageHandoff(ctx, c, explicit)
	if !explicit && !replace && ctx.Err() == nil {
		if resume, err := appsettings.LoadResume(s.base); err == nil {
			replace, paused = prepareIdlePackageHandoff(ctx, c, resume)
		}
	}
	var restartErr error
	if replace && s.pairs.Status().Job == "" {
		// The replacement verifies the running agent and the saved peer before
		// reconnecting. This is also needed if the retiring agent has faulted.
		restartErr = syscall.Exec(packagedWorkspace, []string{packagedWorkspace, "--package-resume"}, os.Environ())
	}
	if restartErr != nil && generation > 0 {
		_ = appsettings.UpdateResult(s.base, generation, "RESTART_FAILED", true, time.Now())
	}
	if paused {
		resumeCtx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
		defer cancel()
		s.resumePackagePeer(resumeCtx)
	}
	return false, restartErr
}

type packageSession interface {
	Status(context.Context) (localapi.Status, error)
	PauseForMaintenance(context.Context) (localapi.OperationResult, error)
}

func preparePackageHandoff(ctx context.Context, client packageSession, explicit bool) (replace, paused bool) {
	status, err := client.Status(ctx)
	if err != nil {
		return false, false
	}
	if explicit && activePackageSession(status.State) {
		result, err := client.PauseForMaintenance(ctx)
		if err != nil || (result.Status != "COMPLETED" && result.Code != "session_failed") {
			return false, false
		}
		paused = result.Status == "COMPLETED"
		status, err = client.Status(ctx)
		if !paused {
			return err == nil && status.State == "FAULTED", false
		}
	}
	return err == nil && (status.State == "LOCAL" || status.State == "FAULTED"), paused
}

type idlePackageSession interface {
	Status(context.Context) (localapi.Status, error)
	PauseIdleForMaintenance(context.Context, string) (localapi.OperationResult, error)
}

func prepareIdlePackageHandoff(ctx context.Context, client idlePackageSession, resume appsettings.Resume) (replace, paused bool) {
	if resume.ManualStop || resume.Alias == "" || resume.Fingerprint == "" {
		return false, false
	}
	status, err := client.Status(ctx)
	if err != nil || status.State != "CONNECTED" || status.PeerAlias != resume.Alias || status.ResumeState != "SAVED" {
		return false, false
	}
	result, err := client.PauseIdleForMaintenance(ctx, resume.Fingerprint)
	if err != nil || result.Status != "COMPLETED" || result.Code != "disconnected" {
		return false, false
	}
	status, err = client.Status(ctx)
	return err == nil && status.State == "LOCAL", true
}

// A scheduled APT update can be picked up after a verified idle pause.
// Both update paths wait until the package installation has completed.
func (s *WorkspaceService) followInstalledPackage() {
	if s.self != packagedWorkspace {
		return
	}
	running, err := os.Stat("/proc/self/exe")
	if err != nil {
		return
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
		}
		s.packages.mu.Lock()
		switch s.packages.status.State {
		case "CHECKING", "INSTALLING", "RESTARTING":
			s.packages.mu.Unlock()
			continue
		}
		disk, err := os.Stat(packagedWorkspace)
		if err == nil {
			ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
			pending := s.packages.followReplacement(ctx, running, disk, s.restartPackagedWorkspace)
			cancel()
			s.scheduledPackagePending.Store(pending)
		}
		s.packages.mu.Unlock()
	}
}

// The caller holds mu. A broken installed image can be retried by Update now
// or superseded by a new package, without pausing input on every poll.
func (p *packageUpdate) followReplacement(ctx context.Context, running, installed os.FileInfo, restart func(context.Context, bool) (bool, error)) bool {
	if os.SameFile(running, installed) || p.failedRestart != nil && os.SameFile(p.failedRestart, installed) {
		return false
	}
	// Preserve an explicit handoff deferred by the file maintenance gate.
	if _, err := restart(ctx, p.status.State == "WAITING_SAFE"); err != nil {
		p.recordRestartFailure(installed)
		return false
	}
	return true
}

func (p *packageUpdate) recordRestartFailure(installed os.FileInfo) {
	p.failedRestart = installed
	p.status.State = "FAILED"
}

// This runs in the replacement app. Replacing a faulted agent is subject to the
// same session, crash-guard, pairing, and runtime identity checks as an idle one.
func (s *WorkspaceService) preparePackagedAgent() {
	if s.self != packagedWorkspace {
		return
	}
	// A transfer may start between the current app's last check and exec.
	// The retiring agent owns the final fence and is retried when it is busy.
	ctx, cancel := context.WithTimeout(s.ctx, 16*time.Minute)
	defer cancel()
	c, err := localapi.OpenClient(s.control)
	if err != nil {
		return
	}
	i, err := c.Runtime(ctx)
	if err != nil || i.Protocol != localapi.AgentProtocol {
		return
	}
	resume := len(os.Args) == 2 && os.Args[1] == "--package-resume"
	revision := buildinfo.Read().Revision
	if i.Generation <= localapi.AgentGeneration && i.Build != revision {
		if !retirePackagedAgent(ctx, c, i.Instance, revision) {
			return
		}
		if launcher.EnsureAgentAfterUpgrade(ctx, s.base, s.self, i.Instance) != nil {
			return
		}
		c, err = localapi.OpenClient(s.control)
		if err != nil {
			return
		}
		i, err = c.Runtime(ctx)
		if err != nil {
			return
		}
		resume = true
		s.beginPackageObservation()
	}
	if resume && i.Generation == localapi.AgentGeneration && i.Build == revision {
		s.resumePackagePeer(ctx)
	}
}

func retirePackagedAgent(ctx context.Context, client interface {
	StopForUpgrade(context.Context, string, int, string) (localapi.OperationResult, error)
}, instance, revision string) bool {
	for guardTries := 0; ctx.Err() == nil; {
		attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
		result, err := client.StopForUpgrade(attempt, instance, localapi.AgentGeneration, revision)
		cancel()
		if err != nil {
			return false
		}
		var delay time.Duration
		switch result.Code {
		case "guard_exit_pending":
			guardTries++
			if guardTries >= 5 {
				return false
			}
			delay = 250 * time.Millisecond
		case "file_transfer_busy":
			delay = time.Second
		default:
			return result.Status == "COMPLETED" && result.Code == "upgrade_stop_requested"
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
	return false
}

func (s *WorkspaceService) beginPackageObservation() {
	saved, err := appsettings.LoadResume(s.base)
	s.updateObservation.Begin(buildinfo.Read().Revision, productpanel.WorkspaceUpdateLaunch{}, saved, err, time.Now())
	s.updateObservation.TrackHistory(s.base)
}

func (s *WorkspaceService) resumePackagePeer(ctx context.Context) {
	s.packageResume.Run(ctx, s.raw,
		func() (appsettings.Resume, error) { return appsettings.LoadResume(s.base) },
		s.requestPeerConnection)
}

func matchesIdleReceipt(version, path string, receipt []byte) bool {
	var image syscall.Stat_t
	if packageGeneration(version) == 0 || syscall.Stat(path, &image) != nil {
		return false
	}
	return string(receipt) == fmt.Sprintf("krasis-workspace=%s %d %d %d\n", version, image.Dev, image.Ino, image.Ctim.Nano())
}
