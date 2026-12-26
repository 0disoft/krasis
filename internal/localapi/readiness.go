package localapi

import (
	"context"
	"net/http"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

const readinessPath = "/v2/workspace/readiness"

type readinessQuery struct {
	Peer string `json:"peer"`
}

type RecoveryEvent struct {
	Stopped  bool   `json:"stopped,omitempty"`
	Initial  bool   `json:"initial,omitempty"`
	Started  int64  `json:"started"`
	Finished int64  `json:"finished,omitempty"`
	Attempts int    `json:"attempts"`
	Reason   string `json:"reason"`
	Updated  bool   `json:"updated,omitempty"`
}

type RecoveryProgress struct {
	Restored  bool            `json:"restored,omitempty"`
	Events    []RecoveryEvent `json:"events"`
	Next      int64           `json:"next,omitempty"`
	Searching bool            `json:"searching,omitempty"`
	CanRetry  bool            `json:"canRetry,omitempty"`
}

// WorkspaceReadiness is a local diagnostic snapshot, never an input grant.
type GroupSummary struct {
	ID       string `json:"id"`
	Phase    string `json:"phase"`
	Floor    uint64 `json:"floor,string"`
	Revision uint64 `json:"revision,string"`
}
type WorkspaceReadiness struct {
	Group          *GroupSummary     `json:"group,omitempty"`
	Progress       *RecoveryProgress `json:"progress,omitempty"`
	Edge           string            `json:"edge,omitempty"`
	ClipboardLocal string            `json:"clipboardLocal,omitempty"`
	ClipboardPeer  string            `json:"clipboardPeer,omitempty"`
	FileLink       string            `json:"fileLink,omitempty"`

	Recovery       string `json:"recovery,omitempty"`
	Missing        bool   `json:"missing,omitempty"`
	Saved          string `json:"saved"`
	Vote           bool   `json:"vote"`
	Link           string `json:"link"`
	LocalInput     string `json:"localInput"`
	PeerInput      string `json:"peerInput"`
	Online         bool   `json:"online"`
	LastSeenMillis int64  `json:"lastSeenMillis"`
}

func (c *Client) Readiness(ctx context.Context, peer string) (WorkspaceReadiness, error) {
	var result WorkspaceReadiness
	if peer != "" && !v1.ValidHex(peer, 64) {
		return result, ErrProtocol
	}
	err := c.requestHeaders(ctx, http.MethodPost, readinessPath, readinessQuery{peer}, &result, map[string]string{"X-Krasis-Group": "1", "X-Krasis-Recovery": "1", "X-Krasis-Feature-Readiness": "1", "X-Krasis-Recovery-Progress": "1"})
	return result, err
}

func (h *handler) readiness(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w)
		return
	}
	var q readinessQuery
	if r.URL.RawQuery != "" || decodeStrict(r.Body, &q) != nil || q.Peer != "" && !v1.ValidHex(q.Peer, 64) {
		writeJSON(w, http.StatusBadRequest, WorkspaceReadiness{})
		return
	}
	op, ok := h.operations.(interface {
		Readiness(context.Context, string) WorkspaceReadiness
	})
	if !ok {
		writeJSON(w, http.StatusNotFound, WorkspaceReadiness{})
		return
	}
	result := op.Readiness(r.Context(), q.Peer)
	if r.Header.Get("X-Krasis-Group") != "1" {
		result.Group = nil
	}
	if r.Header.Get("X-Krasis-Recovery-Progress") != "1" {
		result.Progress = nil
	}
	if r.Header.Get("X-Krasis-Recovery") != "1" {
		result.Recovery = ""
		result.Missing = false
	}
	if r.Header.Get("X-Krasis-Feature-Readiness") != "1" {
		result.Edge, result.ClipboardLocal, result.ClipboardPeer, result.FileLink = "", "", "", ""
	}
	writeJSON(w, http.StatusOK, result)
}
