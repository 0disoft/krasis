package localapi

import (
	"context"
	"net/http"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

const cutoverPath = "/v2/workspace/cutover"

// CutoverRequest is a local decision. Both hosts review the same topology
// revision, but their staging revisions and import digests are independent.
type CutoverRequest struct {
	Intent    string        `json:"intent"`
	Operation string        `json:"operation"`
	Revision  uint64        `json:"revision"`
	Stage     uint64        `json:"stage"`
	Port      uint16        `json:"port"`
	Review    v1.PairReview `json:"review"`
	Approval  string        `json:"approval,omitempty"`
}

type CutoverResult struct {
	Code     string `json:"code"`
	Edge     string `json:"edge,omitempty"`
	Approval string `json:"approval,omitempty"`
}

func (q CutoverRequest) Valid() bool {
	r := q.Review
	return (q.Intent == "activate" || q.Intent == "withdraw" || q.Intent == "input") && v1.ValidHex(q.Operation, 32) &&
		q.Revision == 1 && q.Stage > 0 && q.Port >= 1024 && v1.ValidHex(r.Plan, 64) && v1.ValidHex(r.Peer, 64) &&
		v1.ValidHex(r.LocalDisplay, 32) && v1.ValidHex(r.RemoteDisplay, 32) && r.LocalDisplay != r.RemoteDisplay &&
		(q.Approval == "" || v1.ValidHex(q.Approval, 64))
}

func (c *Client) Cutover(ctx context.Context, q CutoverRequest) (CutoverResult, error) {
	var result CutoverResult
	if !q.Valid() {
		return result, ErrProtocol
	}
	err := c.request(ctx, http.MethodPost, cutoverPath, q, &result)
	return result, err
}

func (h *handler) cutover(w http.ResponseWriter, r *http.Request) {
	op, ok := h.operations.(interface {
		Cutover(context.Context, CutoverRequest) CutoverResult
	})
	if !ok {
		writeJSON(w, http.StatusNotFound, CutoverResult{Code: "unsupported"})
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w)
		return
	}
	var q CutoverRequest
	if r.URL.RawQuery != "" || decodeStrict(r.Body, &q) != nil || !q.Valid() {
		writeJSON(w, http.StatusBadRequest, CutoverResult{Code: "invalid_request"})
		return
	}
	writeJSON(w, http.StatusOK, op.Cutover(r.Context(), q))
}
