//go:build desktop && (linux || windows)

package workspacehost

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// MigrationCheck only exposes aggregate counts to the webview.
type MigrationSummary struct {
	Code       string         `json:"code"`
	Devices    int            `json:"devices"`
	Conflicts  int            `json:"conflicts"`
	Missing    int            `json:"missing"`
	Review     int            `json:"review"`
	Comparison *v1.Comparison `json:"comparison,omitempty"`
	Outdated   bool           `json:"outdated"`
}

func (s *WorkspaceService) MigrationCheck() MigrationSummary {
	fail := MigrationSummary{Code: "unavailable"}
	if !s.live() {
		return fail
	}
	ctx, cancel := context.WithTimeout(s.ctx, 4*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return fail
	}
	r, err := client.CompareMigration(ctx)
	if err != nil || r.Code != "checked" && r.Code != "review_required" {
		return fail
	}
	return MigrationSummary{r.Code, r.Devices, r.Conflicts, r.Missing, r.Review, r.Comparison, r.Outdated}
}

// WorkspaceReadiness returns only the selected peer's diagnostic fields.
func (s *WorkspaceService) WorkspaceReadiness(peer string) localapi.WorkspaceReadiness {
	if s.live() {
		ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
		defer cancel()
		if client, err := localapi.OpenClient(s.control); err == nil {
			if result, err := client.Readiness(ctx, peer); err == nil {
				return result
			}
		}
	}
	return localapi.WorkspaceReadiness{}
}
