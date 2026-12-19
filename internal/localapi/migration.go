package localapi

import (
	"context"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	"net/http"
)

const comparisonHeader = "X-Krasis-Compare-Routes"
const migrationPath = "/v2/migration"

func (c *Client) Migration(ctx context.Context, req v1.Request) (v1.Report, error) {
	return c.migration(ctx, req, nil)
}
func (c *Client) CompareMigration(ctx context.Context) (v1.Report, error) {
	return c.migration(ctx, v1.Request{Action: "check"}, map[string]string{comparisonHeader: "1"})
}
func (c *Client) migration(ctx context.Context, req v1.Request, headers map[string]string) (v1.Report, error) {
	var r v1.Report
	if !req.Valid() {
		return r, ErrProtocol
	}
	err := c.requestHeaders(ctx, http.MethodPost, migrationPath, req, &r, headers)
	if err == nil && r.Schema != v1.MigrationSchema {
		return v1.Report{}, ErrProtocol
	}
	return r, err
}
func (h *handler) migration(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w)
		return
	}
	var req v1.Request
	if r.URL.RawQuery != "" || decodeStrict(r.Body, &req) != nil || !req.Valid() {
		writeJSON(w, http.StatusBadRequest, v1.Report{Schema: v1.MigrationSchema, Code: "invalid_request"})
		return
	}
	op, ok := h.operations.(interface {
		Migration(context.Context, v1.Request) v1.Report
	})
	if !ok {
		writeJSON(w, http.StatusNotFound, v1.Report{Schema: v1.MigrationSchema, Code: "unsupported"})
		return
	}
	result := op.Migration(r.Context(), req)
	if req.Action != "check" || r.Header.Get(comparisonHeader) != "1" {
		result.Comparison = nil
	}
	writeJSON(w, http.StatusOK, result)
}
