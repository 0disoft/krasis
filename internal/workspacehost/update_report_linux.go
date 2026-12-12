//go:build desktop && linux

package workspacehost

import (
	"context"
	"os/exec"
	"strconv"
	"strings"

	"github.com/0disoft/krasis/internal/peerupdate"
)

func packageGeneration(version string) int {
	version, ok := strings.CutPrefix(version, "0.9.4~preview.g")
	if !ok {
		return 0
	}
	g, r, ok := strings.Cut(version, "-")
	gen, err := strconv.Atoi(g)
	rev, revErr := strconv.Atoi(r)
	if !ok || err != nil || revErr != nil || gen < 1 || gen > 1000000 || rev < 1 || rev > 99 || strconv.Itoa(gen) != g || strconv.Itoa(rev) != r {
		return 0
	}
	return gen
}

func aptChannelGeneration(data string) int {
	best := 0
	for _, row := range strings.Split(data, "\n") {
		fields := strings.Split(row, "|")
		if len(fields) != 3 || strings.TrimSpace(fields[0]) != "krasis-workspace" {
			continue
		}
		origin := strings.Fields(fields[2])
		if len(origin) > 0 && strings.TrimSuffix(origin[0], "/") == "https://github.com/0disoft/krasis/releases/download/ubuntu-preview-apt" {
			best = max(best, packageGeneration(strings.TrimSpace(fields[1])))
		}
	}
	return best
}

func installedPackageVersion(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "/usr/bin/dpkg-query", "-W", "-f=${Status}|${Version}", "krasis-workspace").Output()
	if err != nil {
		return ""
	}
	version, ok := strings.CutPrefix(string(out), "install ok installed|")
	if !ok {
		return ""
	}
	return version
}

// A matching generation alone cannot prove an interrupted Debian revision upgrade.
func packageInstalled(id, installed string) bool {
	fields := strings.Split(id, ";")
	return len(fields) == 4 && fields[0] == "krasis-workspace" && fields[2] == "amd64" && fields[3] == krasisAPTOrigin && packageGeneration(installed) > 0 && fields[1] == installed
}

func (s *WorkspaceService) desktopVersions(ctx context.Context, refresh bool) peerupdate.DesktopUpdate {
	status := s.PackageUpdateStatus()
	if status.State == "UNAVAILABLE" {
		return peerupdate.DesktopUpdate{Channel: "MANUAL"}
	}
	r := &s.reporter
	if refresh {
		r.installed = packageGeneration(installedPackageVersion(ctx))
		r.candidate = 0
		// Read only the existing APT index. Never request a network refresh here.
		cmd := exec.CommandContext(ctx, "/usr/bin/apt-cache", "madison", "krasis-workspace")
		cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
		if data, err := cmd.Output(); err == nil {
			r.candidate = aptChannelGeneration(string(data))
		}
	}
	return peerupdate.DesktopUpdate{Channel: "APT", Installed: r.installed, Candidate: max(status.Generation, r.candidate)}
}
