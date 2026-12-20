//go:build linux

package workspacehost

import (
	"context"
	"os/exec"
	"strings"

	"github.com/0disoft/krasis/internal/peerupdate"
)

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

const automaticAPTConfig = "/usr/lib/krasis/update.conf"

// Read the same private index as the systemd updater. PackageKit observes
// the system index independently and cannot establish the automatic version.
func automaticAPTGeneration(ctx context.Context, config string) int {
	cmd := exec.CommandContext(ctx, "/usr/bin/apt-cache", "-c", config, "madison", "krasis-workspace")
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	data, err := cmd.Output()
	if err != nil {
		return 0
	}
	return aptChannelGeneration(string(data))
}

func (r *updateReporter) aptVersions(ctx context.Context, refresh bool) peerupdate.DesktopUpdate {
	if refresh {
		r.installed = packageGeneration(installedPackageVersion(ctx))
		r.candidate = automaticAPTGeneration(ctx, automaticAPTConfig)
	}
	return peerupdate.DesktopUpdate{Channel: "APT", Installed: r.installed, Candidate: r.candidate}
}
