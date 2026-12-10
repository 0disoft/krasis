package localapi

import (
	"context"
	"net/http"
	"path/filepath"

	"github.com/0disoft/krasis/internal/peerupdate"
)

const deviceFilesPath = "/v1/device-files"

type DeviceFilesRequest struct {
	Action string `json:"action"`
	Peer   string `json:"peer,omitempty"`
	ID     string `json:"id,omitempty"`
	Path   string `json:"path,omitempty"`
}

type DeviceFilesResult struct {
	Code      string                   `json:"code"`
	Transfers peerupdate.FileTransfers `json:"transfers"`
}

func (r DeviceFilesRequest) valid() bool {
	pathOK := len(r.Path) <= 4096 && filepath.IsAbs(r.Path)
	switch r.Action {
	case "STATUS", "STATUS_HISTORY", "STATUS_PROGRESS", "MAINTENANCE":
		return r.Peer == "" && r.ID == "" && r.Path == ""
	case "SEND":
		return validFingerprint(r.Peer) && r.ID == "" && pathOK
	case "ACCEPT":
		return validFingerprint(r.Peer) && validCollectionID(r.ID) && pathOK
	case "DECLINE", "CANCEL":
		return validFingerprint(r.Peer) && validCollectionID(r.ID) && r.Path == ""
	}
	return false
}

func (c *Client) DeviceFiles(ctx context.Context, request DeviceFilesRequest) (DeviceFilesResult, error) {
	var result DeviceFilesResult
	limit := int64(maxResponseBytes)
	if request.Action == "STATUS_HISTORY" || request.Action == "STATUS_PROGRESS" {
		limit += peerupdate.ReceivedHistoryBytes
	}
	err := c.requestHeadersLimit(ctx, http.MethodPost, deviceFilesPath, request, &result, nil, limit)
	return result, err
}

func (h *handler) deviceFiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w)
		return
	}
	var request DeviceFilesRequest
	if r.URL.RawQuery != "" || decodeStrict(r.Body, &request) != nil || !request.valid() {
		writeJSON(w, http.StatusBadRequest, DeviceFilesResult{Code: "invalid_request"})
		return
	}
	op, ok := h.operations.(interface {
		DeviceFiles(context.Context, DeviceFilesRequest) DeviceFilesResult
	})
	if !ok {
		writeJSON(w, http.StatusOK, DeviceFilesResult{Code: "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, op.DeviceFiles(r.Context(), request))
}

// Older resident agents do not provide the transfer fence. A verified runtime
// generation is used to distinguish this from a failed check on a new agent.
func (c *Client) DeviceFilesReadyForMaintenance(ctx context.Context) bool {
	runtime, err := c.Runtime(ctx)
	if err != nil {
		return false
	}
	if runtime.Generation < peerupdate.FileResumeGeneration {
		return true
	}
	result, err := c.DeviceFiles(ctx, DeviceFilesRequest{Action: "MAINTENANCE"})
	return err == nil && result.Code == "ok"
}
