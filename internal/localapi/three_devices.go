package localapi

import (
	"context"
	"errors"
	"net/http"
	"runtime"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
)

const boundaryLayoutPath = "/v2/three-device-layout"
const threeDevicesPath = "/v1/three-device-layout"

type ThreeDeviceRequest struct {
	Layout *appsettings.ThreeDeviceLayout `json:"layout,omitempty"`
}

type ThreeDeviceResult struct {
	FourAvailable bool                          `json:"fourAvailable,omitempty"`
	Code          string                        `json:"code"`
	Layout        appsettings.ThreeDeviceLayout `json:"layout"`
	FirstEdge     control.ScreenEdge            `json:"firstEdge,omitempty"`
	SecondEdge    control.ScreenEdge            `json:"secondEdge,omitempty"`
}

func (client *Client) ThreeDevices(ctx context.Context, request ThreeDeviceRequest) (ThreeDeviceResult, error) {
	var result ThreeDeviceResult
	err := client.request(ctx, http.MethodPost, boundaryLayoutPath, request, &result)
	if errors.Is(err, ErrNotFound) && (request.Layout == nil || request.Layout.Third == "") {
		result = ThreeDeviceResult{}
		err = client.request(ctx, http.MethodPost, threeDevicesPath, request, &result)
	}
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
	if request.Layout != nil && request.Layout.Third != "" && (r.URL.Path != boundaryLayoutPath || runtime.GOOS != "windows") {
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
	result := ops.ThreeDevices(r.Context(), request)
	if r.URL.Path == boundaryLayoutPath {
		result.FourAvailable = runtime.GOOS == "windows"
	} else if result.Layout.Third != "" {
		result = ThreeDeviceResult{Code: "preview_upgrade"}
	}
	writeJSON(w, http.StatusOK, result)
}
