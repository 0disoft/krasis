//go:build (windows || linux) && desktop

package workspacehost

import (
	"context"
	"errors"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"time"
)

// ClipboardSettings intentionally has no clipboard value or content field.
type ClipboardSettings = localapi.ClipboardAccessStatus

func (s *WorkspaceService) ClipboardStatus() ClipboardSettings {
	if !s.live() {
		return ClipboardSettings{Code: "unavailable"}
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return ClipboardSettings{Code: "unavailable"}
	}
	status, err := client.ClipboardPolicyStatus(ctx)
	if err == nil {
		return status
	}
	if !errors.Is(err, localapi.ErrNotFound) {
		return ClipboardSettings{Code: "unavailable"}
	}
	// A previous agent can still report consent and transfer state.
	value, err := client.Update(ctx, localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "STATUS"})
	if err != nil || value.Code != "ok" {
		return ClipboardSettings{Code: "unavailable"}
	}
	return ClipboardSettings{Peer: value.Status.ClipboardPeer, Code: "ok", Transfer: value.Status.ClipboardTransfer}
}

func (s *WorkspaceService) ClipboardRetryPermission(peer string) ClipboardSettings {
	if !s.live() {
		return ClipboardSettings{Code: "unavailable"}
	}
	s.clipGate.Lock()
	defer s.clipGate.Unlock()
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return ClipboardSettings{Code: "unavailable"}
	}
	status, err := client.RetryClipboardPermission(ctx, peer)
	if err != nil {
		return ClipboardSettings{Code: "rejected"}
	}
	if status.Code == "ok" {
		return s.ClipboardStatus()
	}
	return status
}

func (s *WorkspaceService) ClipboardChoice(peer string) string {
	if !s.live() {
		return ""
	}
	return appsettings.ClipboardChoice(s.base, peer)
}

func (s *WorkspaceService) ClipboardRestricted(peer, scope string) ClipboardSettings {
	switch scope {
	case "text":
		return s.setClipboardConsent(peer, "ENABLE_TEXT")
	case "images":
		return s.setClipboardConsent(peer, "ENABLE_IMAGES")
	default:
		return ClipboardSettings{Code: "rejected"}
	}
}

func (s *WorkspaceService) ClipboardSessionText(peer string) ClipboardSettings {
	return s.setClipboardConsent(peer, "ENABLE_TEXT_SESSION")
}

func (s *WorkspaceService) ClipboardSet(peer string, enable bool) ClipboardSettings {
	action := "DISABLE"
	if enable {
		action = "ENABLE"
	}
	return s.setClipboardConsent(peer, action)
}
func (s *WorkspaceService) setClipboardConsent(peer, action string) ClipboardSettings {
	if !s.live() {
		return ClipboardSettings{Code: "unavailable"}
	}
	s.clipGate.Lock()
	defer s.clipGate.Unlock()
	req := localapi.ClipboardRequest{Action: action, Peer: peer}
	if !req.Valid() {
		return ClipboardSettings{Code: "invalid_peer"}
	}
	// Reset even on an ambiguous transport result. A rapid off/on transition
	// must not publish text copied while sharing was disabled.
	s.clipEpoch.Add(1)
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return ClipboardSettings{Code: "unavailable"}
	}
	// The agent is the final permission/trust authority. Only its acknowledged
	// result may change the displayed switch; no optimistic consent state.
	value, err := client.Clipboard(ctx, req)
	if err != nil || value.Code != "ok" {
		return ClipboardSettings{Code: "rejected"}
	}
	if action == "ENABLE" || action == "ENABLE_TEXT" || action == "ENABLE_IMAGES" {
		_ = appsettings.RememberClipboardChoice(s.base, peer, action)
	}
	return s.ClipboardStatus()
}

func (s *WorkspaceService) ClipboardLimit(peer string) string {
	if !s.live() {
		return ""
	}
	return appsettings.ClipboardLimit(s.base, peer)
}
func (s *WorkspaceService) SaveClipboardLimit(peer, limit string) bool {
	action := map[string]string{"text": "LIMIT_TEXT", "images": "LIMIT_IMAGES", "all": "LIMIT_ALL"}[limit]
	return action != "" && s.setClipboardConsent(peer, action).Code == "ok" && s.ClipboardLimit(peer) == limit
}
