//go:build !workspace_preview || (!linux && !windows)

package residentagent

func (*Operations) configureWorkspaceData() {}
