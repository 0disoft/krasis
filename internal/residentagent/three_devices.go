package residentagent

import (
	"context"
	"runtime"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/truststore"
	"github.com/0disoft/krasis/internal/wininput"
)

type layoutPeer struct {
	alias, fingerprint string
	edge               control.ScreenEdge
	rearm              int32
	overlap            control.EdgeOverlap
}

type layoutPair []layoutPeer

// Keep legacy response fields independent from the internal routing table.
func (p layoutPair) edgeAt(i int) control.ScreenEdge {
	if i < 0 || i >= len(p) {
		return ""
	}
	return p[i].edge
}

// Resolve routes from an exact current identity and edge. No route can
// silently substitute for a missing, moved or revoked source.
func (p layoutPair) routes(fingerprint string, edge control.ScreenEdge) layoutPair {
	var targets layoutPair
	found := false
	ids := map[string]bool{}
	edges := map[control.ScreenEdge]bool{}
	for _, member := range p {
		if member.fingerprint == "" || !member.edge.Valid() || ids[member.fingerprint] || edges[member.edge] {
			return nil
		}
		ids[member.fingerprint], edges[member.edge] = true, true
		if member.fingerprint == fingerprint && member.edge == edge {
			found = true
			continue
		}
		targets = append(targets, member)
	}
	if !found {
		return nil
	}
	return targets
}

func (o *Operations) layoutPair(layout appsettings.ThreeDeviceLayout) (layoutPair, string) {
	if !layout.Enabled() {
		return layoutPair{}, "ok"
	}
	if !layout.Valid() || (layout.Third != "" && runtime.GOOS != "windows") {
		return layoutPair{}, "preview_unsupported"
	}
	store, ok := o.trust.(interface {
		WorkspaceConnectionOverlap(string, bool) (truststore.ConnectionProfile, truststore.PeerRecord, string, control.EdgeOverlap, error)
	})
	if !ok {
		return layoutPair{}, "unavailable"
	}
	document, err := o.trust.List()
	if err != nil {
		return layoutPair{}, "preview_missing_layout"
	}
	aliases := make(map[string]string, len(document.Peers))
	for _, record := range document.Peers {
		if record.RevokedAt == nil {
			aliases[record.Fingerprint] = record.Alias
		}
	}
	var pair layoutPair
	occupied := map[control.ScreenEdge]bool{}
	for _, fp := range []string{layout.First, layout.Second, layout.Third} {
		if fp == "" {
			continue
		}
		alias, found := aliases[fp]
		if !found {
			return nil, "preview_missing_layout"
		}
		profile, peer, vertical, overlap, err := store.WorkspaceConnectionOverlap(alias, true)
		if err != nil || peer.RevokedAt != nil || peer.Fingerprint != fp || profile.Fingerprint != fp {
			return nil, "preview_missing_layout"
		}
		edge := control.ScreenEdge(profile.Edge)
		if vertical != "" {
			edge = control.ScreenEdge(vertical)
		}
		if !edge.Valid() {
			return nil, "preview_missing_layout"
		}
		if occupied[edge] {
			return nil, "preview_same_edge"
		}
		occupied[edge] = true
		pair = append(pair, layoutPeer{alias, fp, edge, profile.Rearm(), overlap})
	}
	return pair, "ok"
}

func (o *Operations) ThreeDevices(ctx context.Context, request localapi.ThreeDeviceRequest) localapi.ThreeDeviceResult {
	if o.localAppData == "" || !verticalLayoutSupported() {
		return localapi.ThreeDeviceResult{Code: "preview_unsupported"}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if ctx.Err() != nil || o.root.Err() != nil {
		return localapi.ThreeDeviceResult{Code: "unavailable"}
	}
	if request.Layout == nil {
		layout, err := appsettings.LoadThreeDeviceLayout(o.localAppData)
		if err != nil {
			return localapi.ThreeDeviceResult{Code: "unavailable"}
		}
		pair, code := o.layoutPair(layout)
		return localapi.ThreeDeviceResult{Code: code, Layout: layout, FirstEdge: pair.edgeAt(0), SecondEdge: pair.edgeAt(1)}
	}
	if o.sessionDone != nil || o.inputSwitch != nil || o.updateApplying || o.sessionFaulted {
		return localapi.ThreeDeviceResult{Code: "preview_disconnect_first"}
	}
	if !request.Layout.Valid() {
		return localapi.ThreeDeviceResult{Code: "invalid_request"}
	}
	pair, code := o.layoutPair(*request.Layout)
	if code != "ok" {
		return localapi.ThreeDeviceResult{Code: code}
	}
	if err := appsettings.SaveThreeDeviceLayout(o.localAppData, *request.Layout); err != nil {
		return localapi.ThreeDeviceResult{Code: "unavailable"}
	}
	return localapi.ThreeDeviceResult{Code: "ok", Layout: *request.Layout, FirstEdge: pair.edgeAt(0), SecondEdge: pair.edgeAt(1)}
}

type boundarySwitch struct {
	owner       *sessionObserver
	done        chan struct{}
	source      layoutPeer
	target      layoutPeer
	pause       func(func()) bool
	gesture     *wininput.BoundaryContinuation
	interrupted func() bool
}

func (observer *sessionObserver) alternatePeers(current productConnection) layoutPair {
	o := observer.operations
	if o.localAppData == "" || !verticalLayoutSupported() || appsettings.ShortcutOnly(o.localAppData) {
		return nil
	}
	layout, err := appsettings.LoadThreeDeviceLayout(o.localAppData)
	if err != nil || !layout.Enabled() {
		return nil
	}
	pair, code := o.layoutPair(layout)
	if code != "ok" {
		return nil
	}
	return pair.routes(current.peer.CertificateSHA256, current.edge)
}

func (observer *sessionObserver) routeBoundary(current productConnection, target layoutPeer, pause func(func()) bool, config control.BoundaryConfig, intent control.BoundaryIntent, interrupted func() bool) {
	if !observer.routing.CompareAndSwap(false, true) {
		return
	}
	o := observer.operations
	go func() {
		defer observer.routing.Store(false)
		trigger := boundarySwitch{
			done: observer.done, owner: observer,
			source: layoutPeer{fingerprint: current.peer.CertificateSHA256, edge: current.edge},
			target: target, pause: pause, interrupted: interrupted,
		}
		if config.Edge.Valid() && o.updates != nil &&
			preparedBoundaryTarget(o.updates.InspectWorkspace(target.fingerprint, time.Now()), target) {
			trigger.gesture = wininput.WatchBoundaryContinuation(o.root, config, intent)
		}
		_, _ = o.switchInput(o.root, localapi.OperationRequest{PeerAlias: target.alias, Fingerprint: target.fingerprint}, &trigger)
	}()
}

func (o *Operations) boundarySwitchTargetCurrent(trigger *boundarySwitch) bool {
	if appsettings.ShortcutOnly(o.localAppData) {
		return false
	}
	layout, err := appsettings.LoadThreeDeviceLayout(o.localAppData)
	if err != nil || !layout.Enabled() {
		return false
	}
	pair, code := o.layoutPair(layout)
	if code != "ok" {
		return false
	}
	for _, next := range pair.routes(trigger.source.fingerprint, trigger.source.edge) {
		if next.fingerprint != "" && next == trigger.target {
			return o.updates == nil || boundaryAvailable(o.updates.InspectWorkspace(next.fingerprint, time.Now()), next)
		}
	}
	return false
}

// The management cache is advisory. Trust, exact layout, the old session's
// release, and native admission are still checked on the actual switch path.
func preparedBoundaryTarget(v peerupdate.WorkspaceInspection, target layoutPeer) bool {
	return boundaryReason(v, target) == "prepared"
}

func boundaryAvailable(v peerupdate.WorkspaceInspection, target layoutPeer) bool {
	switch boundaryReason(v, target) {
	case "prepared", "second_push", "legacy":
		return true
	}
	return false
}

// Keep legacy peers eligible for a second push without claiming their entry
// direction was verified. Only a prepared Windows peer can continue a gesture.
func boundaryReason(v peerupdate.WorkspaceInspection, target layoutPeer) string {
	if !v.Online {
		return "offline"
	}
	switch v.State {
	case peerupdate.InputWaitingPermission, peerupdate.InputPermissionExpired:
		return "permission"
	case "":
	default:
		return "busy"
	}
	hints, remote := v.Capabilities, target.edge.Opposite()
	if hints.InputEdge.Valid() {
		if hints.InputEdge != remote {
			return "direction"
		}
		if v.Platform == "windows" && !hints.InputSwitchReady {
			return "windows_wait"
		}
	}
	if hints.EdgeProfile != target.overlap.Reversed().Profile(remote) {
		return "overlap"
	}
	if !hints.InputEdge.Valid() {
		return "legacy"
	}
	if v.Platform == "windows" {
		return "prepared"
	}
	return "second_push"
}
