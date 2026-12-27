package localapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"unicode/utf8"

	"github.com/0disoft/krasis/internal/peerupdate"
)

const recipientsHeader = "X-Krasis-File-Recipients"
const resumeWindowHeader = "X-Krasis-Resume-Window"
const deviceFilesPath = "/v1/device-files"

type DeviceFilesRequest struct {
	Retries    []peerupdate.FileRetryTarget `json:"retries,omitempty"`
	Recipients []string                     `json:"recipients,omitempty"`
	Action     string                       `json:"action"`
	Peer       string                       `json:"peer,omitempty"`
	ID         string                       `json:"id,omitempty"`
	Path       string                       `json:"path,omitempty"`
	Paths      []string                     `json:"paths,omitempty"`
}

type DeviceFilesResult struct {
	Skipped   map[string]string        `json:"skipped,omitempty"`
	Code      string                   `json:"code"`
	Transfers peerupdate.FileTransfers `json:"transfers"`
}

func (r DeviceFilesRequest) valid() bool {
	if r.Action == "QUEUE_RETRY_SELECTED" {
		return r.Recipients == nil && r.Peer == "" && r.ID == "" && r.Path == "" && peerupdate.ValidFileRetries(r.Retries, r.Paths)
	}
	if r.Retries != nil {
		return false
	}
	if r.Action == "QUEUE_MULTI" {
		if len(r.Recipients) < 2 || len(r.Recipients) > peerupdate.MaxFileRecipients || r.Peer != "" {
			return false
		}
		seen := map[string]bool{}
		for _, fp := range r.Recipients {
			if !validFingerprint(fp) || seen[fp] {
				return false
			}
			seen[fp] = true
		}
		r.Action, r.Peer, r.Recipients = "QUEUE_ADD", r.Recipients[0], nil
	}
	if r.Recipients != nil {
		return false
	}
	if r.Action == "QUEUE_ADD" || r.Action == "QUEUE_FOLDER" {
		if r.Action == "QUEUE_FOLDER" && (!filepath.IsAbs(r.Path) || len(r.Path) > 4096) {
			return false
		}
		if !validFingerprint(r.Peer) || r.ID != "" || r.Action == "QUEUE_ADD" && r.Path != "" || len(r.Paths) == 0 || len(r.Paths) > peerupdate.MaxQueuedFiles {
			return false
		}
		for _, path := range r.Paths {
			if !peerupdate.ValidQueuedFilePath(path) {
				return false
			}
		}
		return true
	}
	if r.Paths != nil {
		return false
	}
	pathOK := len(r.Path) <= 4096 && filepath.IsAbs(r.Path)
	switch r.Action {
	case "STATUS", "STATUS_HISTORY", "STATUS_PROGRESS", "STATUS_QUEUE", "STATUS_QUEUE_PROGRESS", "STATUS_BATCH", "STATUS_BATCH_PROGRESS", "MAINTENANCE":
		return r.Peer == "" && r.ID == "" && r.Path == ""
	case "LIMITS":
		return validFingerprint(r.Peer) && r.ID == "" && r.Path == ""
	case "SEND":
		return validFingerprint(r.Peer) && r.ID == "" && pathOK
	case "QUEUE_RETRY":
		return validFingerprint(r.Peer) && validCollectionID(r.ID) && peerupdate.ValidQueuedFilePath(r.Path)
	case "ACCEPT", "BATCH_COPY", "BATCH_ACCEPT":
		return validFingerprint(r.Peer) && validCollectionID(r.ID) && pathOK
	case "QUEUE_PAUSE", "QUEUE_RESUME", "QUEUE_REMOVE", "QUEUE_NEXT":
		return r.Peer == "" && validCollectionID(r.ID) && r.Path == ""
	case "DECLINE", "CANCEL", "BATCH_DECLINE":
		return validFingerprint(r.Peer) && validCollectionID(r.ID) && r.Path == ""
	}
	return false
}

func (c *Client) DeviceFiles(ctx context.Context, request DeviceFilesRequest) (DeviceFilesResult, error) {
	// JSON replaces malformed UTF-8 with U+FFFD, which can name a different file.
	if !utf8.ValidString(request.Path) {
		switch request.Action {
		case "ACCEPT", "BATCH_ACCEPT", "BATCH_COPY":
			return DeviceFilesResult{Code: "unsafe_folder"}, nil
		default:
			return DeviceFilesResult{Code: "invalid_file"}, nil
		}
	}
	for _, path := range request.Paths {
		if !utf8.ValidString(path) {
			return DeviceFilesResult{Code: "invalid_file"}, nil
		}
	}
	var result DeviceFilesResult
	if request.Action == "QUEUE_RETRY_SELECTED" || request.Action == "QUEUE_MULTI" || request.Action == "QUEUE_FOLDER" || request.Action == "QUEUE_ADD" {
		data, err := json.Marshal(request)
		if err != nil || len(data) > maxRequestBytes {
			return DeviceFilesResult{Code: "queue_full"}, nil
		}
	}
	limit := int64(maxResponseBytes)
	if request.Action == "STATUS_HISTORY" || request.Action == "STATUS_PROGRESS" || request.Action == "STATUS_QUEUE_PROGRESS" || request.Action == "STATUS_BATCH_PROGRESS" {
		limit += peerupdate.ReceivedHistoryBytes
	}
	headers := map[string]string{recipientsHeader: "1"}
	if request.Action == "STATUS_BATCH_PROGRESS" {
		headers[resumeWindowHeader] = "1"
	}
	err := c.requestHeadersLimit(ctx, http.MethodPost, deviceFilesPath, request, &result, headers, limit)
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
	result := op.DeviceFiles(r.Context(), request)
	if q := result.Transfers.Queue; q != nil && r.Header.Get(recipientsHeader) != "1" {
		q.MaxRecipients = 0
		q.Others = nil
	}
	// Old local readers strictly decode jobs. Only emit deadline information
	// when the progress reader explicitly requests it.
	if request.Action != "STATUS_BATCH_PROGRESS" || r.Header.Get(resumeWindowHeader) != "1" {
		if result.Transfers.Outgoing != nil {
			result.Transfers.Outgoing.ResumeSeconds = 0
		}
		for i := range result.Transfers.Incoming {
			result.Transfers.Incoming[i].ResumeSeconds = 0
		}
	}
	writeJSON(w, http.StatusOK, result)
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
