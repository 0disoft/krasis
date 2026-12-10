package localapi

import (
	"context"
	"net/http"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
)

const threeDevicesPath = "/v1/three-device-layout"

type ThreeDeviceRequest struct {
	Layout *appsettings.ThreeDeviceLayout `json:"layout,omitempty"`
}

type ThreeDeviceResult struct {
	Code       string                        `json:"code"`
	Layout     appsettings.ThreeDeviceLayout `json:"layout"`
	FirstEdge  control.ScreenEdge            `json:"firstEdge,omitempty"`
	SecondEdge control.ScreenEdge            `json:"secondEdge,omitempty"`
}

func (client *Client) ThreeDevices(ctx context.Context, request ThreeDeviceRequest) (ThreeDeviceResult, error) {
	var result ThreeDeviceResult
	err := client.request(ctx, http.MethodPost, threeDevicesPath, request, &result)
	return result, err
}

func (h *handler) threeDevices(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w)
		return
	}
	var request ThreeDeviceRequest
	if r.URL.RawQuery != "" || decodeStrict(r.Body, &request) != nil || request.Layout != nil && !request.Layout.Valid() {
		writeJSON(w, http.StatusBadRequest, ThreeDeviceResult{Code: "invalid_request"})
		return
	}
	ops, ok := h.operations.(interface {
		ThreeDevices(context.Context, ThreeDeviceRequest) ThreeDeviceResult
	})
	if !ok {
		writeJSON(w, http.StatusOK, ThreeDeviceResult{Code: "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, ops.ThreeDevices(r.Context(), request))
}
