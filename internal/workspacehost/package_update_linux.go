//go:build linux && desktop

package workspacehost

import (
	"context"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/buildinfo"
	"github.com/0disoft/krasis/internal/launcher"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productpanel"
	"github.com/godbus/dbus/v5"
)

const packagedWorkspace = "/usr/lib/krasis/krasis"

type PackageUpdateSnapshot struct {
	State      string `json:"state"`
	Generation int    `json:"generation"`
}

type packageUpdate struct {
	mu     sync.Mutex
	status PackageUpdateSnapshot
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

// The renderer supplies neither package IDs nor the version, path or flags.
func (s *WorkspaceService) StartPackageUpdate() PackageUpdateSnapshot {
	s.packages.mu.Lock()
	defer s.packages.mu.Unlock()
	if s.self != packagedWorkspace || runtime.GOARCH != "amd64" {
		return PackageUpdateSnapshot{State: "UNAVAILABLE"}
	}
	switch s.packages.status.State {
	case "CHECKING", "INSTALLING", "RESTARTING":
		return s.packages.status
	}
	s.packages.status = PackageUpdateSnapshot{State: "CHECKING"}
	go s.updatePackage()
	return s.packages.status
}

func (s *WorkspaceService) setPackageUpdate(state string, generation int) {
	s.packages.mu.Lock()
	s.packages.status = PackageUpdateSnapshot{State: state, Generation: generation}
	s.packages.mu.Unlock()
}

func (s *WorkspaceService) updatePackage() {
	generation := 0
	fail := func() { s.setPackageUpdate("FAILED", generation) }
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Minute)
	defer cancel()
	running, err := os.Stat("/proc/self/exe")
	if err != nil {
		fail()
		return
	}
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		fail()
		return
	}
	defer bus.Close()
	if _, err = packageKitTransaction(ctx, bus, "RefreshCache", true, true); err != nil {
		fail()
		return
	}
	packages, err := packageKitTransaction(ctx, bus, "GetUpdates", false, uint64(0))
	if err != nil {
		fail()
		return
	}
	id, generation, err := krasisAPTCandidate(packages, localapi.AgentGeneration)
	if err != nil {
		fail()
		return
	}
	if id != "" {
		simulated, err := packageKitTransaction(ctx, bus, "UpdatePackages", false, pkOnlyTrusted|pkSimulate, []string{id})
		if err != nil || !krasisOnlyUpgrade(simulated, id) {
			fail()
			return
		}
		s.setPackageUpdate("INSTALLING", generation)
		if _, err = packageKitTransaction(ctx, bus, "UpdatePackages", true, pkOnlyTrusted, []string{id}); err != nil {
			fail()
			return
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
	s.setPackageUpdate("RESTARTING", generation)
	if !s.restartPackagedWorkspace(ctx, true) {
		fail()
	}
}

func activePackageSession(state string) bool {
	return state == "CONNECTED" || state == "CONNECTING" || state == "RECONNECTING"
}

func (s *WorkspaceService) restartPackagedWorkspace(ctx context.Context, explicit bool) bool {
	c, err := localapi.OpenClient(s.control)
	if err != nil {
		return false
	}
	status, err := c.Status(ctx)
	if err != nil {
		return false
	}
	paused := false
	if explicit && activePackageSession(status.State) {
		result, err := c.PauseForMaintenance(ctx)
		if err != nil || result.Status != "COMPLETED" {
			return false
		}
		paused = true
	}
	view, err := c.Status(ctx)
	if err == nil && view.State == "LOCAL" && s.pairs.Status().Job == "" {
		args := []string{packagedWorkspace}
		if paused {
			args = append(args, "--package-resume")
		}
		_ = syscall.Exec(packagedWorkspace, args, os.Environ())
	}
	if paused {
		s.resumePackagePeer(ctx)
	}
	return false
}

// A scheduled APT update can be picked up while idle. An explicit update may
// retire an active session only after the package installation has completed.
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
		if err == nil && !os.SameFile(running, disk) {
			ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
			s.restartPackagedWorkspace(ctx, false)
			cancel()
		}
		s.packages.mu.Unlock()
	}
}

// This runs in the replacement app. Check the actual running agent before
// resuming. Same-generation mismatches and rejected upgrades remain untouched.
func (s *WorkspaceService) preparePackagedAgent() {
	if s.self != packagedWorkspace {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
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
	if i.Generation < localapi.AgentGeneration {
		result, err := c.StopForUpgrade(ctx, i.Instance, localapi.AgentGeneration, revision)
		if err != nil || result.Status != "COMPLETED" {
			return
		}
		// On Linux the response precedes actual endpoint retirement.
		for ctx.Err() == nil {
			live, err := c.Runtime(ctx)
			if err != nil || live.Instance != i.Instance {
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
		if launcher.EnsureAgent(ctx, s.base, s.self) != nil {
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
	}
	if resume && i.Generation == localapi.AgentGeneration && i.Build == revision {
		s.resumePackagePeer(ctx)
	}
}

func (s *WorkspaceService) resumePackagePeer(ctx context.Context) {
	bridge := productpanel.NewDesktopBridge(ctx, s.open)
	productpanel.ResumeAtLogin(ctx, bridge.Refresh(),
		func() (appsettings.Resume, error) { return appsettings.LoadResume(s.base) },
		func(alias, fp string) productpanel.BridgeSnapshot {
			v := bridge.Resume(alias, fp)
			if v.Code == "ok" {
				s.requestPeerConnection(fp)
			}
			return v
		})
}
