//go:build desktop && (linux || windows)

package workspacehost

import "github.com/0disoft/krasis/internal/productpanel"

func (s *WorkspaceService) DiagnosticsStatus() productpanel.DiagnosticsSnapshot {
	return s.diagnostics.Status()
}
func (s *WorkspaceService) DiagnosticsExport(peer string) productpanel.DiagnosticsSnapshot {
	return s.diagnostics.Export(peer)
}
func (s *WorkspaceService) DiagnosticsCollect() productpanel.DiagnosticsSnapshot {
	return s.diagnostics.BeginCollect()
}
func (s *WorkspaceService) DiagnosticsOpen() productpanel.DiagnosticsSnapshot {
	return s.diagnostics.OpenFolder()
}
