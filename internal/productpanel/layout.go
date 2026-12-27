package productpanel

import (
	"context"
	"errors"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/truststore"
)

// SetLayout changes only this PC's exit edge, without re-pairing or replacing an address.
func SetLayout(ctx context.Context, open func() (Client, error), fingerprint, edge string) View {
	return setBoundary(ctx, open, fingerprint, edge, 0)
}

func SetRearm(ctx context.Context, open func() (Client, error), fingerprint string, distance int32) View {
	return setBoundary(ctx, open, fingerprint, "", distance)
}

func setBoundary(ctx context.Context, open func() (Client, error), fingerprint, edge string, distance int32) View {
	c, err := open()
	if err != nil {
		return View{Notice: "에이전트에 접근할 수 없습니다."}
	}
	current := func() (Client, error) { return c, nil }
	view := Execute(ctx, current, "refresh", "")
	request, valid := layoutEditRequest(view, fingerprint, edge, distance)
	if view.State != "LOCAL" || !valid {
		view.Notice = "연결 해제 후 기기를 다시 선택하세요."
		return view
	}
	editor, ok := c.(interface {
		Connection(context.Context, localapi.ConnectionRequest) (localapi.ConnectionResult, error)
	})
	if !ok {
		view.Notice = "새로고침으로 에이전트를 업데이트하세요."
		return view
	}
	result, err := editor.Connection(ctx, request)
	if err != nil || result.Status != "COMPLETED" || result.Code != "connection_saved" {
		view.Notice = "배치 저장을 확인하지 못했습니다. 새로고침하거나 기존 연결 설정을 확인하세요."
		return view
	}
	view.Notice = "이 PC의 배치를 저장했습니다. 상대 PC에서도 반대 방향을 선택한 뒤 연결하세요."
	if distance != 0 {
		view.Notice = "이 PC의 경계 재진입 여유를 저장했습니다. 다음 연결부터 적용됩니다."
	}
	return view
}

func layoutEditRequest(view View, fingerprint, edge string, distance int32) (localapi.ConnectionRequest, bool) {
	alias := layoutPeerAlias(view, fingerprint)
	if alias == "" {
		return localapi.ConnectionRequest{}, false
	}
	request := localapi.ConnectionRequest{PeerAlias: alias, Fingerprint: fingerprint}
	switch {
	case distance == 0 && truststore.ValidEdge(edge):
		request.Action, request.Edge = "SET_EDGE", edge
	case edge == "" && truststore.ValidRearm(distance):
		request.Action, request.RearmDistance = "SET_REARM", distance
	default:
		return localapi.ConnectionRequest{}, false
	}
	return request, true
}

func layoutPeerAlias(view View, fingerprint string) string {
	if len(fingerprint) != 64 {
		return ""
	}
	alias := ""
	for name, id := range view.Fingerprints {
		if id == fingerprint {
			alias = name
		}
	}
	return alias
}

type LayoutSnapshot struct {
	workspaceProtocol bool
	Boundary          *localapi.BoundaryCheck `json:"boundary,omitempty"`
	OverlapAvailable  bool                    `json:"overlapAvailable,omitempty"`
	Overlap           *control.EdgeOverlap    `json:"overlap,omitempty"`
	VerticalAvailable bool                    `json:"verticalAvailable,omitempty"`
	Edge              string                  `json:"edge"`
	Rearm             int32                   `json:"rearm"`
	Code              string                  `json:"code"`
}

func layoutFailure(code string) LayoutSnapshot {
	return LayoutSnapshot{Edge: "RIGHT", Rearm: 32, Code: code}
}

func LayoutStatus(ctx context.Context, open func() (Client, error), fingerprint string) LayoutSnapshot {
	if len(fingerprint) != 64 {
		return layoutFailure("invalid_peer")
	}
	c, err := open()
	if err != nil {
		return layoutFailure("unavailable")
	}
	view := Execute(ctx, func() (Client, error) { return c, nil }, "refresh", "")
	alias := layoutPeerAlias(view, fingerprint)
	if alias == "" {
		return layoutFailure("invalid_peer")
	}
	editor, ok := c.(interface {
		Connection(context.Context, localapi.ConnectionRequest) (localapi.ConnectionResult, error)
	})
	if !ok {
		return layoutFailure("unavailable")
	}
	got, err := editor.Connection(ctx, localapi.ConnectionRequest{Action: "SHOW_WORKSPACE_BOUNDARY", PeerAlias: alias, Fingerprint: fingerprint})
	if errors.Is(err, localapi.ErrProtocol) {
		got, err = editor.Connection(ctx, localapi.ConnectionRequest{Action: "SHOW_WORKSPACE_OVERLAP", PeerAlias: alias, Fingerprint: fingerprint})
	}
	if errors.Is(err, localapi.ErrProtocol) {
		got, err = editor.Connection(ctx, localapi.ConnectionRequest{Action: "SHOW_WORKSPACE_LAYOUT", PeerAlias: alias, Fingerprint: fingerprint})
	}
	extended := !errors.Is(err, localapi.ErrProtocol)
	if !extended {
		got, err = editor.Connection(ctx, localapi.ConnectionRequest{Action: "SHOW", PeerAlias: alias})
	}
	if err != nil {
		return layoutFailure("unavailable")
	}
	if got.Code == "connection_not_configured" {
		return layoutFailure("unconfigured")
	}
	if got.Status != "COMPLETED" || got.Profile == nil || !truststore.ValidEdge(got.Profile.Edge) {
		return layoutFailure("rejected")
	}
	if got.Profile.Fingerprint != fingerprint {
		return layoutFailure("invalid_peer")
	}
	v := layoutSnapshot(got)
	v.workspaceProtocol = extended
	return v
}

func LayoutSet(ctx context.Context, open func() (Client, error), fingerprint, edge string) LayoutSnapshot {
	return writeLayout(ctx, open, fingerprint, edge, 0, nil)
}

func LayoutRearm(ctx context.Context, open func() (Client, error), fingerprint string, distance int32) LayoutSnapshot {
	return writeLayout(ctx, open, fingerprint, "", distance, nil)
}

func LayoutOverlap(ctx context.Context, open func() (Client, error), fingerprint string, overlap control.EdgeOverlap) LayoutSnapshot {
	return writeLayout(ctx, open, fingerprint, "", 0, &overlap)
}

func writeLayout(ctx context.Context, open func() (Client, error), fingerprint, edge string, distance int32, overlap *control.EdgeOverlap) LayoutSnapshot {
	c, err := open()
	if err != nil {
		return layoutFailure("unavailable")
	}
	view := Execute(ctx, func() (Client, error) { return c, nil }, "refresh", "")
	request, valid := layoutEditRequest(view, fingerprint, edge, distance)
	if overlap != nil && overlap.Valid() {
		if alias := layoutPeerAlias(view, fingerprint); alias != "" {
			request = localapi.ConnectionRequest{Action: "SET_WORKSPACE_OVERLAP", PeerAlias: alias, Fingerprint: fingerprint, Overlap: overlap}
			valid = true
		}
	}
	if distance == 0 && truststore.ValidVerticalEdge(edge) {
		if alias := layoutPeerAlias(view, fingerprint); alias != "" {
			request = localapi.ConnectionRequest{PeerAlias: alias, Fingerprint: fingerprint, Action: "SET_WORKSPACE_EDGE", Edge: edge}
			valid = true
		}
	}
	if !valid {
		return layoutFailure("invalid_peer")
	}
	if view.State != "LOCAL" {
		status := LayoutStatus(ctx, func() (Client, error) { return c, nil }, fingerprint)
		status.Code = "not_local"
		return status
	}
	editor, ok := c.(interface {
		Connection(context.Context, localapi.ConnectionRequest) (localapi.ConnectionResult, error)
	})
	if !ok {
		return layoutFailure("unavailable")
	}
	if request.Action == "SET_EDGE" {
		current := LayoutStatus(ctx, func() (Client, error) { return c, nil }, fingerprint)
		if current.Code != "ok" {
			return current
		}
		if current.workspaceProtocol {
			request.Action = "SET_WORKSPACE_EDGE"
		}
	}
	got, err := editor.Connection(ctx, request)
	if err != nil {
		return layoutFailure("unavailable")
	}
	if got.Status != "COMPLETED" || got.Code != "connection_saved" || got.Profile == nil {
		if got.Code == "vertical_layout_unavailable" || got.Code == "overlap_unavailable" {
			return layoutFailure(got.Code)
		}
		if got.Code == "connection_not_configured" {
			return layoutFailure("unconfigured")
		}
		return layoutFailure("rejected")
	}
	if request.Action == "SET_REARM" || request.Action == "SET_WORKSPACE_EDGE" {
		return LayoutStatus(ctx, func() (Client, error) { return c, nil }, fingerprint)
	}
	return layoutSnapshot(got)
}

func layoutSnapshot(got localapi.ConnectionResult) LayoutSnapshot {
	edge := got.Profile.Edge
	if got.VerticalAvailable && truststore.ValidVerticalEdge(got.WorkspaceEdge) {
		edge = got.WorkspaceEdge
	}
	return LayoutSnapshot{Boundary: got.Boundary, Edge: edge, Rearm: got.Profile.Rearm(), Code: "ok", VerticalAvailable: got.VerticalAvailable, OverlapAvailable: got.OverlapAvailable, Overlap: got.Overlap}
}
