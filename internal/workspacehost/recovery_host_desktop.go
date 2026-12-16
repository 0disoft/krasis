//go:build desktop && (linux || windows)

package workspacehost

import (
	"context"
	"runtime"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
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

func (s *WorkspaceService) EdgeGesture(fp string) string {
	if runtime.GOOS != "windows" || !s.live() {
		return "unsupported"
	}
	value, err := appsettings.EdgeGesture(s.base, fp)
	if err != nil {
		return "unsupported"
	}
	return value
}
func (s *WorkspaceService) SaveEdgeGesture(fp, value string) bool {
	return runtime.GOOS == "windows" && s.live() && s.checkWorkspaceMembers(map[string]string{fp: ""}) == "" && appsettings.SaveEdgeGesture(s.base, fp, value) == nil
}

func (s *WorkspaceService) PeerFeatures(fp string) *peerupdate.FeatureReport {
	return s.inspectCapability(fp, "INSPECT_FEATURES").Features
}
func (s *WorkspaceService) OfferRecoveryName(fp string) bool {
	return s.inspectCapability(fp, "OFFER_NAME").Code == "ok"
}
func (s *WorkspaceService) SuggestedName(fp string) string {
	return s.inspectCapability(fp, "READ_NAME").RecoveryName
}
func (s *WorkspaceService) inspectCapability(fp, action string) localapi.UpdateResult {
	if s.live() {
		ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
		defer cancel()
		if c, err := localapi.OpenClient(s.control); err == nil {
			if v, err := c.Update(ctx, localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: action, Peer: fp}); err == nil && v.Code == "ok" {
				return v
			}
		}
	}
	return localapi.UpdateResult{}
}

func (s *WorkspaceService) PointerPercent(fp string) int {
	if !s.live() {
		return 100
	}
	return appsettings.PointerPercent(s.base, fp)
}
func (s *WorkspaceService) SavePointerPercent(fp string, percent int) bool {
	return s.live() && s.checkWorkspaceMembers(map[string]string{fp: ""}) == "" && appsettings.SavePointerPercent(s.base, fp, percent) == nil
}
