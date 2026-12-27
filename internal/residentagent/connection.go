package residentagent

import (
	"context"
	"errors"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/truststore"
)

type connectionStore interface {
	Connection(string) (truststore.ConnectionProfile, error)
	SetConnection(string, truststore.ConnectionSettings) (truststore.ConnectionProfile, error)
}

func (operations *Operations) Connection(ctx context.Context, request localapi.ConnectionRequest) (localapi.ConnectionResult, error) {
	result, err := operations.connectionProfile(ctx, request)
	if err != nil || request.Action != "SHOW_WORKSPACE_BOUNDARY" || result.Profile == nil || result.Overlap == nil || operations.updates == nil {
		return result, err
	}
	// Read the management cache after releasing the settings lock.
	edge := control.ScreenEdge(result.Profile.Edge)
	if result.WorkspaceEdge != "" {
		edge = control.ScreenEdge(result.WorkspaceEdge)
	}
	observed := operations.updates.InspectWorkspace(request.Fingerprint, time.Now())
	result.Boundary = &localapi.BoundaryCheck{Reason: boundaryReason(observed, layoutPeer{edge: edge, overlap: *result.Overlap})}
	if observed.Online {
		result.Boundary.Expires = observed.LastSeen.Add(peerupdate.WorkspaceFreshness).UnixMilli()
	}
	return result, nil
}

func (operations *Operations) connectionProfile(ctx context.Context, request localapi.ConnectionRequest) (localapi.ConnectionResult, error) {
	result := localapi.ConnectionResult{SchemaVersion: localapi.ConnectionSchemaVersion, Status: "REJECTED", Code: "invalid_request"}
	if !request.Valid() {
		return result, nil
	}
	store, ok := operations.trust.(connectionStore)
	if !ok {
		result.Code = "not_configured"
		return result, nil
	}
	// Serialize setting changes against Connect. Keep the session snapshot stable
	// even if another alias or future topology would refer to the same peer.
	operations.mu.Lock()
	defer operations.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if request.Action == "RETRY_NETWORK" {
		result.Code = "retry_unavailable"
		if operations.canRetryLocked(request.Fingerprint) && request.PeerAlias == operations.peerAlias {
			p, err := store.Connection(request.PeerAlias)
			if err == nil && p.Fingerprint == request.Fingerprint && ctx.Err() == nil && operations.canRetryLocked(request.Fingerprint) {
				operations.sessionOutcome.nextRetry = time.Time{}
				operations.sessionOutcome.retryNetwork()
				result.Code, result.Status, result.Profile = "retry_requested", "COMPLETED", &p
			}
		}
		return result, nil
	}
	if request.Action == "CONFIRM_NETWORK" {
		return operations.confirmNetwork(request, result), nil
	}
	readOnly := request.Action == "SHOW" || request.Action == "SHOW_WORKSPACE_LAYOUT" || request.Action == "SHOW_WORKSPACE_BOUNDARY" || request.Action == "SHOW_WORKSPACE_OVERLAP"
	if !readOnly && operations.sessionDone != nil {
		result.Code = "active_session_requires_disconnect"
		return result, nil
	}
	var profile truststore.ConnectionProfile
	var err error
	extended := request.Action == "SHOW_WORKSPACE_BOUNDARY" || request.Action == "SHOW_WORKSPACE_OVERLAP" || request.Action == "SET_WORKSPACE_OVERLAP"
	workspace := extended || request.Action == "SHOW_WORKSPACE_LAYOUT" || request.Action == "SET_WORKSPACE_EDGE"
	supported := workspace && verticalLayoutSupported()
	var workspaceEdge string
	var overlap control.EdgeOverlap
	switch {
	case extended:
		editor, ok := operations.trust.(interface {
			WorkspaceConnectionOverlap(string, bool) (truststore.ConnectionProfile, truststore.PeerRecord, string, control.EdgeOverlap, error)
			SetWorkspaceOverlap(string, string, control.EdgeOverlap) (truststore.ConnectionProfile, string, error)
		})
		if !ok {
			result.Code = "not_configured"
			return result, nil
		}
		if readOnly {
			profile, _, workspaceEdge, overlap, err = editor.WorkspaceConnectionOverlap(request.PeerAlias, supported)
		} else {
			overlap = *request.Overlap
			if overlap.Enabled() && !supported {
				result.Code = "overlap_unavailable"
				return result, nil
			}
			profile, workspaceEdge, err = editor.SetWorkspaceOverlap(request.PeerAlias, request.Fingerprint, overlap)
			if !supported {
				workspaceEdge = ""
			}
		}
	case request.Action == "SHOW_WORKSPACE_LAYOUT" && supported:
		editor, ok := operations.trust.(interface {
			WorkspaceConnection(string) (truststore.ConnectionProfile, truststore.PeerRecord, string, error)
		})
		if !ok {
			result.Code = "not_configured"
			return result, nil
		}
		profile, _, workspaceEdge, err = editor.WorkspaceConnection(request.PeerAlias)
	case request.Action == "SET_WORKSPACE_EDGE":
		editor, ok := operations.trust.(interface {
			SetWorkspaceVerticalEdge(string, string, string) (truststore.ConnectionProfile, error)
			SetWorkspaceHorizontalEdge(string, string, string) (truststore.ConnectionProfile, error)
		})
		if !ok {
			result.Code = "not_configured"
			return result, nil
		}
		if truststore.ValidVerticalEdge(request.Edge) {
			if !supported {
				result.Code = "vertical_layout_unavailable"
				return result, nil
			}
			profile, err = editor.SetWorkspaceVerticalEdge(request.PeerAlias, request.Fingerprint, request.Edge)
			workspaceEdge = request.Edge
		} else {
			profile, err = editor.SetWorkspaceHorizontalEdge(request.PeerAlias, request.Fingerprint, request.Edge)
		}
	case request.Action == "SET_REARM":
		editor, ok := operations.trust.(interface {
			SetConnectionRearm(string, string, int32) (truststore.ConnectionProfile, error)
		})
		if !ok {
			result.Code = "not_configured"
			return result, nil
		}
		profile, err = editor.SetConnectionRearm(request.PeerAlias, request.Fingerprint, request.RearmDistance)
	case request.Action == "SET_EDGE":
		editor, ok := operations.trust.(interface {
			SetConnectionEdge(string, string, string) (truststore.ConnectionProfile, error)
		})
		if !ok {
			result.Code = "not_configured"
			return result, nil
		}
		profile, err = editor.SetConnectionEdge(request.PeerAlias, request.Fingerprint, request.Edge)
	case request.Action == "SET":
		profile, err = store.SetConnection(request.PeerAlias, truststore.ConnectionSettings{Address: request.Address, Edge: request.Edge})
		if actual, ok := store.(*truststore.Store); ok && err == nil {
			seedListenerHint(actual, request.PeerAlias, profile)
		}
	default:
		profile, err = store.Connection(request.PeerAlias)
	}
	if err != nil {
		switch {
		case errors.Is(err, truststore.ErrStoreNotFound), errors.Is(err, truststore.ErrPeerNotFound):
			result.Code = "peer_not_found"
		case errors.Is(err, truststore.ErrAliasAmbiguous):
			result.Code = "peer_alias_ambiguous"
		case errors.Is(err, truststore.ErrConnectionNotConfigured):
			result.Code = "connection_not_configured"
		case errors.Is(err, truststore.ErrStoreBusy):
			result.Status = "FAILED"
			result.Code = "trust_store_busy"
		default:
			return result, err
		}
		return result, nil
	}
	if workspace && profile.Fingerprint != request.Fingerprint {
		result.Code = "peer_not_found"
		return result, nil
	}
	result.Status, result.Code, result.Profile = "COMPLETED", "connection_loaded", &profile
	if workspace {
		result.VerticalAvailable, result.WorkspaceEdge = supported, workspaceEdge
	}
	if extended {
		result.OverlapAvailable, result.Overlap = supported, &overlap
	}
	if !readOnly {
		result.Code = "connection_saved"
		operations.recordLocked(result.Code)
	}
	return result, nil
}
