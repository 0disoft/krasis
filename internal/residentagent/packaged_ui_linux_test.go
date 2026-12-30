package residentagent

import (
	"debug/buildinfo"
	"os"
	"runtime/debug"
	"strings"
	"testing"
)

func TestWorkspaceImageAndRevision(t *testing.T) {
	rev := strings.Repeat("b", 40)
	ui := &buildinfo.BuildInfo{Path: "github.com/0disoft/krasis/cmd/krasis", Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: rev}, {Key: "vcs.modified", Value: "false"}}}
	if !matchesWorkspace(ui, rev) || matchesWorkspace(ui, strings.Repeat("a", 40)) {
		t.Fatal("revision mismatch")
	}
	ui.Settings[1].Value = "true"
	if matchesWorkspace(ui, rev) {
		t.Fatal("modified build accepted")
	}
	ui.Settings[1].Value = "false"
	ui.Path += "-agent"
	if matchesWorkspace(ui, rev) {
		t.Fatal("agent accepted as workspace")
	}
	exe, err := os.Executable()
	if err != nil || !sameImage("/proc/self/exe", exe) || sameImage("/proc/self/exe", "/proc/self/status") || packagedUIReady(uint32(os.Getpid())) {
		t.Fatal("unverified process")
	}
}
