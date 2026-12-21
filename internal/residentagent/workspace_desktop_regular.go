//go:build !workspace_preview || (!linux && !windows)

package residentagent

func (*Operations) configureWorkspaceData() {}

func workspaceRing() string { return "OFF" }
