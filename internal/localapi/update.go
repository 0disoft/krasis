package localapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/0disoft/krasis/internal/peerupdate"
)

const UpdateSchema = "krasis.peer-update/v1"
const UpdateInspectionGeneration = 33
const UpdateChannelInspectionGeneration = 580

type UpdateRequest struct {
	Desktop   *peerupdate.DesktopUpdate `json:"desktop,omitempty"`
	Schema    string                    `json:"schema"`
	Action    string                    `json:"action"`
	Peer      string                    `json:"peer,omitempty"`
	Directory string                    `json:"directory,omitempty"`
	ID        string                    `json:"id,omitempty"`
}
type UpdateResult struct {
	LocalWorkspace peerupdate.WorkspaceRuntime `json:"localWorkspace,omitzero"`
	PeerWorkspace  peerupdate.WorkspaceRuntime `json:"peerWorkspace,omitzero"`

	Features     *peerupdate.FeatureReport  `json:"features,omitempty"`
	RecoveryName string                     `json:"recoveryName,omitempty"`
	Evidence     *peerupdate.UpdateEvidence `json:"evidence,omitempty"`
	LocalDesktop *peerupdate.DesktopUpdate  `json:"localDesktop,omitempty"`
	PeerDesktop  *peerupdate.DesktopUpdate  `json:"peerDesktop,omitempty"`
	Hold         string                     `json:"hold,omitempty"`
	PeerInfo     *peerupdate.PeerInspection `json:"peerInfo,omitempty"`
	Schema       string                     `json:"schema"`
	Code         string                     `json:"code"`
	Status       UpdateStatus               `json:"status"`
	Directory    string                     `json:"directory,omitempty"`
	Alias        string                     `json:"alias,omitempty"`
}

// UpdateStatus is the /v1/update response contract for update, clipboard and
// diagnostic consumers. Keep wire changes independent of the manager state.
type UpdateStatus struct {
	ClipboardTransfer  ClipboardTransferStatus `json:"clipboardTransfer"`
	ClipboardPeer      string                  `json:"clipboardPeer,omitempty"`
	Diagnostic         string                  `json:"diagnostic,omitempty"`
	ReceivedDiagnostic string                  `json:"receivedDiagnostic,omitempty"`
	PeerGeneration     int                     `json:"peerGeneration,omitempty"`
	PeerRevision       string                  `json:"peerRevision,omitempty"`
	Bytes              int64                   `json:"bytes,omitempty"`
	Total              int64                   `json:"total,omitempty"`
	State              string                  `json:"state"`
	Allowed            []string                `json:"allowed"`
	ID                 string                  `json:"id,omitempty"`
	Revision           string                  `json:"revision,omitempty"`
	Generation         int                     `json:"generation,omitempty"`
	Peer               string                  `json:"peer,omitempty"`
}

type ClipboardTransferStatus struct {
	State     string `json:"state"`
	Format    string `json:"format,omitempty"`
	Direction string `json:"direction,omitempty"`
	Code      string `json:"code,omitempty"`
	Bytes     int64  `json:"bytes,omitempty"`
	Total     int64  `json:"total,omitempty"`
}

func (r UpdateRequest) Valid() bool {
	if r.Schema != UpdateSchema {
		return false
	}
	if r.Action == "REPORT_RECOVERY" {
		return r.Desktop != nil && r.Desktop.Valid() && r.Desktop.App >= peerupdate.UpdateEvidenceGeneration && validFingerprint(r.Peer) && validPairingID(r.ID) && r.Directory == ""
	}
	if r.Action == "REPORT_DESKTOP" {
		return r.Desktop != nil && r.Desktop.Valid() && r.Peer == "" && r.Directory == "" && r.ID == ""
	}
	if r.Desktop != nil {
		return false
	}
	switch r.Action {
	case "STATUS", "BACKGROUND_STATUS":
		return r.Peer == "" && r.Directory == "" && r.ID == ""
	case "ALLOW", "DENY", "INSPECT", "INSPECT_CHANNEL", "INSPECT_PROGRESS", "INSPECT_FEATURES", "OFFER_NAME", "READ_NAME":
		return validFingerprint(r.Peer) && r.Directory == "" && r.ID == ""
	case "SEND":
		return validFingerprint(r.Peer) && r.Directory != "" && len(r.Directory) < 32768 && !strings.ContainsRune(r.Directory, 0) && r.ID == ""
	case "APPLY", "APPLY_FAILED":
		return validFingerprint(r.Peer) && validPairingID(r.ID) && r.Directory == ""
	default:
		return false
	}
}
func (client *Client) Update(ctx context.Context, request UpdateRequest) (UpdateResult, error) {
	var result UpdateResult
	var headers map[string]string
	if request.Action == "INSPECT_PROGRESS" {
		headers = map[string]string{"X-Krasis-Workspace": "1", "X-Krasis-Update-Evidence": "1"}
	}
	err := client.requestHeaders(ctx, http.MethodPost, "/v1/update", request, &result, headers)
	if err == nil && result.Schema != UpdateSchema {
		err = ErrProtocol
	}
	return result, err
}
func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeMethodNotAllowed(w)
		return
	}
	var request UpdateRequest
	if decodeStrict(r.Body, &request) != nil || !request.Valid() || request.Action == "REPORT_RECOVERY" && request.ID != h.runtime.Instance {
		writeResult(w, http.StatusBadRequest, OperationResult{SchemaVersion: ResultSchemaVersion, Status: "REJECTED", Code: "invalid_request"})
		return
	}
	op, ok := h.operations.(interface {
		Update(context.Context, UpdateRequest) (UpdateResult, error)
	})
	if !ok {
		writeJSON(w, http.StatusOK, UpdateResult{Schema: UpdateSchema, Code: "unsupported"})
		return
	}
	result, err := op.Update(r.Context(), request)
	if err != nil {
		writeInternalFailure(w)
		return
	}
	if request.Action != "INSPECT_PROGRESS" || r.Header.Get("X-Krasis-Update-Evidence") != "1" {
		result.Evidence = nil
	}
	if r.Header.Get("X-Krasis-Workspace") != "1" || request.Action != "INSPECT_PROGRESS" {
		result.LocalWorkspace = peerupdate.WorkspaceRuntime{}
		result.PeerWorkspace = peerupdate.WorkspaceRuntime{}
	}
	writeJSON(w, http.StatusOK, result)
}
