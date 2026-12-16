//go:build desktop && (linux || windows)

package workspacehost

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/transport"
)

type RecoveryName struct {
	Code string `json:"code"`
	Host string `json:"host"`
}

func (s *WorkspaceService) RecoveryName(fp string) RecoveryName { return s.recoveryName(fp, nil) }
func (s *WorkspaceService) SaveRecoveryName(fp, host string) RecoveryName {
	return s.recoveryName(fp, &host)
}
func (s *WorkspaceService) recoveryName(fp string, value *string) RecoveryName {
	fail := RecoveryName{Code: "unavailable"}
	if !s.live() {
		return fail
	}
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return fail
	}
	trust, err := client.Trust(ctx)
	if err != nil {
		return fail
	}
	for _, p := range trust.Peers {
		if p.Fingerprint != fp || p.Revoked {
			continue
		}
		if p.Role != string(transport.AuthenticatedPeerListener) {
			return RecoveryName{Code: "listener"}
		}
		var host string
		if value == nil {
			host, err = appsettings.RecoveryHost(s.base, fp)
		} else {
			host, err = appsettings.SetRecoveryHost(s.base, fp, *value)
		}
		if err != nil {
			return fail
		}
		return RecoveryName{Code: "ok", Host: host}
	}
	return fail
}
