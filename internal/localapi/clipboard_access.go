package localapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/0disoft/krasis/internal/peerupdate"
)

const clipboardPolicyPath = "/v3/clipboard/access"
const clipboardAccessPath = "/v1/clipboard/access"
const clipboardObservationPath = "/v2/clipboard/access"

// ClipboardAccessStatus is opt-in because older local clients strictly decode
// the established clipboard and update responses.
type ClipboardAccessStatus struct {
	Scope       string                                   `json:"scope,omitempty"`
	TextOnly    bool                                     `json:"textOnly,omitempty"`
	Code        string                                   `json:"code"`
	Peer        string                                   `json:"peer"`
	Access      peerupdate.ClipboardAccess               `json:"access,omitempty"`
	PeerAccess  peerupdate.ClipboardAccess               `json:"peerAccess,omitempty"`
	Transfer    ClipboardTransferStatus                  `json:"transfer"`
	Observation *peerupdate.ClipboardTransferObservation `json:"observation,omitempty"`
}

type clipboardRetryRequest struct {
	Peer string `json:"peer"`
}

func (c *Client) ClipboardPolicyStatus(ctx context.Context) (ClipboardAccessStatus, error) {
	var status ClipboardAccessStatus
	err := c.request(ctx, http.MethodGet, clipboardPolicyPath, nil, &status)
	if errors.Is(err, ErrNotFound) {
		return c.DesktopClipboardStatus(ctx)
	}
	return status, err
}

func (c *Client) DesktopClipboardStatus(ctx context.Context) (ClipboardAccessStatus, error) {
	var status ClipboardAccessStatus
	err := c.request(ctx, http.MethodGet, clipboardObservationPath, nil, &status)
	if errors.Is(err, ErrNotFound) {
		status = ClipboardAccessStatus{}
		err = c.request(ctx, http.MethodGet, clipboardAccessPath, nil, &status)
	}
	return status, err
}

func (c *Client) RetryClipboardPermission(ctx context.Context, peer string) (ClipboardAccessStatus, error) {
	var status ClipboardAccessStatus
	if !validFingerprint(peer) {
		return status, ErrProtocol
	}
	err := c.request(ctx, http.MethodPost, clipboardAccessPath, clipboardRetryRequest{Peer: peer}, &status)
	return status, err
}

func (h *handler) clipboardAccess(w http.ResponseWriter, r *http.Request) {
	var retry clipboardRetryRequest
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if r.URL.Path != clipboardAccessPath {
			writeMethodNotAllowed(w)
			return
		}
		if decodeStrict(r.Body, &retry) != nil || !validFingerprint(retry.Peer) {
			writeJSON(w, http.StatusBadRequest, ClipboardAccessStatus{Code: "invalid_request"})
			return
		}
	default:
		writeMethodNotAllowed(w)
		return
	}
	op, ok := h.operations.(interface {
		DesktopClipboard(context.Context, string) ClipboardAccessStatus
	})
	if !ok {
		writeJSON(w, http.StatusNotFound, ClipboardAccessStatus{Code: "unsupported"})
		return
	}
	status := op.DesktopClipboard(r.Context(), retry.Peer)
	if r.URL.Path != clipboardPolicyPath {
		status.TextOnly = false
		status.Scope = ""
	}
	if r.URL.Path == clipboardAccessPath {
		status.Observation = nil
	}
	writeJSON(w, http.StatusOK, status)
}
