package localapi

import (
	"context"
	"net/http"

	"github.com/0disoft/krasis/internal/handoff"
)

func (h *handler) handoffTimings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.URL.RawQuery != "" {
		writeMethodNotAllowed(w)
		return
	}
	op, ok := h.operations.(interface{ HandoffTimings() handoff.TimingReport })
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, op.HandoffTimings())
}
func (c *Client) HandoffTimings(ctx context.Context) (handoff.TimingReport, error) {
	var value handoff.TimingReport
	err := c.request(ctx, http.MethodGet, "/v1/handoff-timings", nil, &value)
	return value, err
}
