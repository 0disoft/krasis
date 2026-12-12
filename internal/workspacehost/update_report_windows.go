//go:build desktop && windows

package workspacehost

import (
	"context"
	"github.com/0disoft/krasis/internal/launchrecord"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/releaseupdate"
)

func (s *WorkspaceService) desktopVersions(_ context.Context, refresh bool) peerupdate.DesktopUpdate {
	if refresh {
		s.reporter.installed = 0
		if record, err := launchrecord.Inspect(s.base); err == nil {
			s.reporter.installed = record.Generation
		}
	}
	channel := "MANUAL"
	if releaseupdate.PublicKey != "" {
		channel = "RELEASE"
		if releaseupdate.Channel == "wifi-preview" {
			channel = "PREVIEW"
		}
	}
	s.release.gate.Lock()
	candidate := s.release.feedGeneration
	s.release.gate.Unlock()
	return peerupdate.DesktopUpdate{Channel: channel, Installed: s.reporter.installed, Candidate: candidate}
}
