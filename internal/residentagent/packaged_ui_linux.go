package residentagent

import (
	"debug/buildinfo"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	agentbuild "github.com/0disoft/krasis/internal/buildinfo"
	"github.com/0disoft/krasis/internal/launchrecord"
)

const aptUI = "/usr/lib/krasis/krasis"

func packagedUIPath() (string, error) {
	if !sameImage("/proc/self/exe", aptUI+"-agent") {
		return "", launchrecord.ErrMissing
	}
	for _, path := range []string{aptUI, aptUI + "-agent"} {
		for name := path; name != "/"; name = filepath.Dir(name) {
			info, err := os.Lstat(name)
			if err != nil {
				return "", err
			}
			if info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 || (name == path && (!info.Mode().IsRegular() || info.Mode()&0111 == 0)) || (name != path && !info.IsDir()) {
				return "", launchrecord.ErrInvalid
			}
		}
	}
	current := agentbuild.Read()
	ui, err := buildinfo.ReadFile(aptUI)
	if err != nil || current.Modified || !matchesWorkspace(ui, current.Revision) {
		return "", launchrecord.ErrInvalid
	}
	return aptUI, nil
}

func matchesWorkspace(ui *buildinfo.BuildInfo, revision string) bool {
	if len(revision) != 40 || ui.Path != "github.com/0disoft/krasis/cmd/krasis" {
		return false
	}
	var same, clean bool
	for _, v := range ui.Settings {
		switch v.Key {
		case "vcs.revision":
			same = v.Value == revision
		case "vcs.modified":
			clean = v.Value == "false"
		}
	}
	return same && clean
}

func sameImage(proc, path string) bool {
	a, err := os.Stat(proc)
	if err != nil {
		return false
	}
	b, err := os.Stat(path)
	return err == nil && os.SameFile(a, b)
}

func packagedUIReady(pid uint32) bool {
	dir := fmt.Sprintf("/proc/%d", pid)
	proc, err := os.Stat(dir)
	if err != nil || proc.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return false
	}
	path, err := packagedUIPath()
	return err == nil && sameImage(dir+"/exe", path)
}
