//go:build linux && desktop

package workspacehost

import (
	"context"
	"github.com/0disoft/krasis/internal/buildinfo"
	"github.com/0disoft/krasis/internal/launcher"
	"github.com/0disoft/krasis/internal/localapi"
	"os"
	"syscall"
	"time"
)

// dpkg atomically replaces the packaged images. Keep the live lease intact;
// the agent serializes StopForUpgrade with new connections and pairing.
func (s *WorkspaceService) followInstalledPackage() {
	const image = "/usr/lib/krasis/krasis"
	if s.self != image {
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
		disk, e := os.Stat(image)
		if e != nil {
			continue
		}
		c, e := localapi.OpenClient(s.control)
		if e != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
		status, e := c.Status(ctx)
		if e == nil && status.State == "LOCAL" {
			info, e := c.Runtime(ctx)
			if e == nil && !os.SameFile(running, disk) {
				// Keep the existing agent until the replacement UI has verified its own version.
				cancel()
				_ = syscall.Exec(image, []string{image}, os.Environ())
				continue
			}
			if e == nil && info.Generation < localapi.AgentGeneration {
				stopped, e := c.StopForUpgrade(ctx, info.Instance, localapi.AgentGeneration, buildinfo.Read().Revision)
				if e == nil && stopped.Status == "COMPLETED" {
					// EnsureAgent can still see the retiring endpoint until it closes.
					for ctx.Err() == nil {
						live, e := c.Runtime(ctx)
						if e != nil || live.Instance != info.Instance {
							break
						}
						time.Sleep(100 * time.Millisecond)
					}
					_ = launcher.EnsureAgent(s.ctx, s.base, s.self)
				}
			}
		}
		cancel()
	}
}
