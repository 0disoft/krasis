package residentagent

import (
	"context"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/truststore"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// A directory may contain several manually selected peers on the same edge.
// Only an explicitly enabled layout may combine them into one routing table.
func (o *Operations) compareLayout(ctx context.Context, p v1.Proposal, peers []truststore.MigrationPeer) *v1.Comparison {
	result := new(v1.Comparison)
	for _, record := range peers {
		if ctx.Err() != nil {
			return nil
		}
		if record.RevokedAt != nil || record.Profile == nil {
			continue
		}
		edge := control.ScreenEdge(record.Profile.Edge)
		if record.Vertical != "" {
			edge = control.ScreenEdge(record.Vertical)
		}
		member := layoutPeer{fingerprint: record.Fingerprint, edge: edge, overlap: record.Overlap, rearm: record.Profile.Rearm()}
		compareRoutes(result, p, layoutPair{member})
	}
	layout, err := appsettings.LoadThreeDeviceLayout(o.localAppData)
	if err != nil {
		result.Invalid++
		return result
	}
	if !layout.Enabled() {
		return result
	}
	pair, code := o.layoutPair(layout)
	if code != "ok" {
		result.Invalid++
		return result
	}
	for _, source := range pair {
		targets := pair.routes(source.fingerprint, source.edge)
		if len(targets) != len(pair)-1 {
			result.Invalid++
			continue
		}
		compareRoutes(result, p, targets)
	}
	return result
}

// Build a disposable document with no grants, addresses or references to
// mutable proposal maps. Confirmation here only enables geometric resolution.
func compareRoutes(result *v1.Comparison, p v1.Proposal, targets layoutPair) {
	local := p.Workspace.Local
	origin := v1.SeedID("placeholder", local)
	sid := v1.SeedID("space", "comparison")
	space := v1.Space{Members: map[string]string{local: ""}, Routes: map[string]v1.Route{}}
	doc := v1.Document{Schema: v1.Schema, Revision: 1, Local: local, Active: sid,
		Spaces: map[string]v1.Space{sid: space}, Devices: map[string]v1.Device{}, Displays: map[string]v1.Display{}}
	add := func(id string) bool {
		screen := v1.SeedID("placeholder", id)
		display, ok := p.Workspace.Displays[screen]
		if !ok || display.Device != id || !p.Workspace.Live(id) {
			return false
		}
		dev := p.Workspace.Devices[id]
		doc.Devices[id] = v1.Device{Key: dev.Key, Generation: dev.Generation}
		display.Confirmed = true
		doc.Displays[screen] = display
		space.Members[id] = ""
		return true
	}
	if !add(local) {
		result.Invalid++
		return
	}
	for _, target := range targets {
		id := v1.SeedID("device", target.fingerprint)
		hint, ok := p.Hints[id]
		if !ok || !add(id) {
			result.Invalid++
			return
		}
		space.Routes[id] = hint
	}
	if doc.Validate() != nil {
		result.Invalid++
		return
	}
	for _, target := range targets {
		id := v1.SeedID("device", target.fingerprint)
		route := space.Routes[id]
		result.Routes++
		if doc.Displays[route.To.Display].Device != id || route.Rearm != target.rearm || route.To.Edge != target.edge.Opposite() || !matchesCrossings(doc, origin, id, target) {
			result.Mismatches++
		}
	}
}

// Probe every whole percentage including both reserved corners, plus a
// midpoint between every adjacent pair. These are normalized logical inputs,
// not observed hardware events or peer authorization decisions.
func matchesCrossings(doc v1.Document, origin, id string, target layoutPeer) bool {
	cfg := control.BoundaryConfig{Edge: target.edge, AvoidCorners: true, ScreenWidth: 201, ScreenHeight: 201, EdgeSpan: target.overlap.Local}
	for i := int32(0); i <= 200; i++ {
		h := control.NormalizeEdgeHeight(i, 0, 201)
		mapped, allowed := target.overlap.Reversed().FromRemote(h)
		allowed = allowed && cfg.AllowsEntryHeight(h)
		resolved, actual, ok := doc.Resolve(origin, target.edge, h)
		if ok != allowed || ok && (resolved != id || actual != mapped) {
			return false
		}
	}
	return true
}
