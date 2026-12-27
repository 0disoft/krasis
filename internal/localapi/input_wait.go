package localapi

import (
	"context"
	"net/http"
)

const inputWaitPath = "/v1/input-wait"

// InputWait reports bucket ceilings, never individual input events.
type InputWait struct {
	Count uint64 `json:"count"`
	P95   int64  `json:"p95CapMicros"`
	P99   int64  `json:"p99CapMicros"`
}

func (h *handler) inputWait(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.URL.RawQuery != "" {
		writeMethodNotAllowed(w)
		return
	}
	op, ok := h.operations.(interface{ InputWait() InputWait })
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, op.InputWait())
}

func (c *Client) InputWait(ctx context.Context) (InputWait, error) {
	var value InputWait
	err := c.request(ctx, http.MethodGet, inputWaitPath, nil, &value)
	return value, err
}
