//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// Convert each host's local orientation into the same canonical decision.
// Replaying the last edit must reproduce the original decision exactly.
func reviewedLayout(s appsettings.PairState, q localapi.CutoverRequest) (appsettings.LayoutDecision, v1.Route, error) {
	fail := func() (appsettings.LayoutDecision, v1.Route, error) {
		return appsettings.LayoutDecision{}, v1.Route{}, v1.ErrStale
	}
	d, r := s.Document, q.Review
	if s.Selection != nil || s.Split.Digest != "" || s.Leader != nil || d.Devices[d.Other()].Key != r.Peer ||
		d.Displays[r.LocalDisplay].Device != d.Local || d.Displays[r.RemoteDisplay].Device != d.Other() ||
		d.Permissions(d.Local, d.Other()) != r.Send || d.Permissions(d.Other(), d.Local) != r.Receive {
		return fail()
	}
	draft := q.Layout
	change := appsettings.LayoutChange{Expected: q.Revision, Operation: draft.ID, Restore: draft.Restore}
	layout, e := s.LayoutAt(q.Revision)
	if e != nil {
		return fail()
	}
	if draft.Restore != 0 {
		layout, e = s.LayoutAt(draft.Restore)
		if e != nil {
			return fail()
		}
	} else {
		from, to := &layout.Route.From, &layout.Route.To
		if layout.First != d.Local {
			from, to = to, from
		}
		from.Edge, to.Edge = draft.Edge, draft.Edge.Opposite()
		from.Span, to.Span = draft.Overlap.Local, draft.Overlap.Remote
		change.Edit = layout
	}
	decision, e := s.PreviewLayout(change)
	if e != nil {
		return fail()
	}
	route := layout.Route
	if layout.First != d.Local {
		route.From, route.To = route.To, route.From
	}
	return decision, route, nil
}
