package localapi

import (
	"context"
	"net/http"
	"net/netip"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

const inputCutoverPath = "/v3/workspace/cutover"
const cutoverPath = "/v2/workspace/cutover"

type LayoutDraft struct {
	ID      string              `json:"id"`
	Restore uint64              `json:"restore,omitempty"`
	Edge    control.ScreenEdge  `json:"edge,omitempty"`
	Overlap control.EdgeOverlap `json:"overlap,omitzero"`
}

// CutoverRequest is a local decision. Both hosts review the same topology
// revision, but their staging revisions and import digests are independent.
type CutoverRequest struct {
	JointMotion   bool           `json:"jointMotion,omitempty"`
	PauseMotion   bool           `json:"pauseMotion,omitempty"`
	MotionAddress string         `json:"motionAddress,omitempty"`
	ReplaceMotion bool           `json:"replaceMotion,omitempty"`
	MotionPort    uint16         `json:"motionPort,omitempty"`
	Allocation    *v2.Allocation `json:"allocation,omitempty"`
	Group         *v2.Command    `json:"group,omitempty"`
	Layout        *LayoutDraft   `json:"layout,omitempty"`
	Intent        string         `json:"intent"`
	Operation     string         `json:"operation"`
	Revision      uint64         `json:"revision"`
	Stage         uint64         `json:"stage"`
	Port          uint16         `json:"port"`
	Review        v1.PairReview  `json:"review"`
	Approval      string         `json:"approval,omitempty"`
}

type GroupStatus struct {
	PauseEligible bool `json:",omitempty"`
	// ID remains the stable command scope. AssignedID is the current input group.
	AssignedID                                             string `json:",omitempty"`
	ObservedRuns, Replaceable, Replaced                    uint64
	BaselineP99Micros, PositionP99Micros                   int64
	PositionFallback                                       bool
	ID, Schema, Phase, Source, Target                      string
	Floor, Revision                                        uint64
	Outstanding                                            bool
	EntryConfirmation, SkipPositions, Swap, MultipleGroups bool
}
type CutoverResult struct {
	Unconfirmed string              `json:"unconfirmed,omitempty"`
	Group       *GroupStatus        `json:"group,omitempty"`
	Overlap     control.EdgeOverlap `json:"overlap,omitzero"`
	Code        string              `json:"code"`
	Edge        string              `json:"edge,omitempty"`
	Approval    string              `json:"approval,omitempty"`
}

func (q CutoverRequest) InputV4() bool {
	return q.Intent == "upgrade-v4" || q.Intent == "rollback-v4" || q.Intent == "session-v4"
}
func (q CutoverRequest) path() string {
	if q.InputV4() {
		return inputCutoverPath
	}
	return cutoverPath
}
func (q CutoverRequest) Exchange() bool {
	return q.Allocation != nil && (q.Intent == "swap" || q.Intent == "rollback")
}
func (q CutoverRequest) GroupSession() bool {
	return q.Intent == "session-v4" || q.Intent == "multi-group" && q.Allocation != nil || q.Intent == "session" || q.ConfirmedSession()
}

func (q CutoverRequest) ConfirmedSession() bool {
	return q.Intent == "entry-confirm" || q.Intent == "skip-positions"
}

func (q CutoverRequest) Valid() bool {
	if q.JointMotion && !q.Exchange() {
		return false
	}
	if q.PauseMotion && !q.ReplaceMotion {
		return false
	}
	if q.MotionAddress != "" {
		addr, err := netip.ParseAddr(q.MotionAddress)
		if !q.ReplaceMotion || err != nil || !addr.Is4() || !(addr.IsPrivate() || addr.IsLoopback()) {
			return false
		}
	}
	if q.ReplaceMotion && q.MotionPort == 0 {
		return false
	}
	if q.MotionPort != 0 && (q.Intent != "session-v4" || q.MotionPort < 1024 || q.MotionPort == q.Port) {
		return false
	}
	change := q.InputV4() || q.GroupSession() || q.Intent == "upgrade" || q.Intent == "rollback" || q.Intent == "swap" || q.Intent == "multi-group"
	if change != (q.Group != nil) || change && (!q.Group.Valid() || q.Group.Revision != q.Revision || q.Group.ID == q.Operation) {
		return false
	}
	if q.Exchange() {
		if q.Port > 65532 {
			return false
		}
		if _, err := q.Allocation.ExchangeFor(*q.Group); err != nil {
			return false
		}
	} else if a := q.Allocation; a != nil && (q.Intent != "multi-group" || !a.Valid(*q.Group) || q.Port == a.Port || q.Port == a.Port+1) {
		return false
	}
	r := q.Review
	if (q.Intent == "layout") != (q.Layout != nil) {
		return false
	}
	if l := q.Layout; l != nil {
		if !v1.ValidHex(l.ID, 32) || l.ID == q.Operation {
			return false
		}
		if l.Restore != 0 {
			if l.Restore >= q.Revision || l.Edge != "" || l.Overlap.Enabled() {
				return false
			}
		} else if !l.Edge.Valid() || !l.Overlap.Enabled() || !l.Overlap.Valid() {
			return false
		}
	}
	return (change || q.Intent == "group-status" || q.Intent == "capabilities" || q.Intent == "activate" || q.Intent == "withdraw" || q.Intent == "input" || q.Intent == "layout") && v1.ValidHex(q.Operation, 32) &&
		q.Revision > 0 && (q.Intent != "activate" || q.Revision == 1) && q.Stage > 0 && q.Port >= 1024 && v1.ValidHex(r.Plan, 64) && v1.ValidHex(r.Peer, 64) &&
		v1.ValidHex(r.LocalDisplay, 32) && v1.ValidHex(r.RemoteDisplay, 32) && r.LocalDisplay != r.RemoteDisplay &&
		(q.Approval == "" || v1.ValidHex(q.Approval, 64))
}

func (c *Client) Cutover(ctx context.Context, q CutoverRequest) (CutoverResult, error) {
	var result CutoverResult
	if !q.Valid() {
		return result, ErrProtocol
	}
	err := c.request(ctx, http.MethodPost, q.path(), q, &result)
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
	if r.URL.RawQuery != "" || decodeStrict(r.Body, &q) != nil || !q.Valid() || q.path() != r.URL.Path {
		writeJSON(w, http.StatusBadRequest, CutoverResult{Code: "invalid_request"})
		return
	}
	writeJSON(w, http.StatusOK, op.Cutover(r.Context(), q))
}
