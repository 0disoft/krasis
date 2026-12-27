//go:build desktop && (linux || windows)

package workspacehost

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productpanel"
)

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

func (s *WorkspaceService) HandoffTimings() *handoff.TimingReport {
	if !s.live() {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return nil
	}
	value, err := client.HandoffTimings(ctx)
	if err != nil {
		return nil
	}
	return &value
}
func (s *WorkspaceService) HandoffStages() *handoff.StageReport {
	if !s.live() {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return nil
	}
	value, err := client.HandoffStages(ctx)
	if err != nil {
		return nil
	}
	return &value
}

func (s *WorkspaceService) InputWait() *localapi.InputWait {
	if !s.live() {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return nil
	}
	value, err := client.InputWait(ctx)
	if err != nil {
		return nil
	}
	return &value
}
