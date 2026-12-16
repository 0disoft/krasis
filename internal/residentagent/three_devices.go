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

type layoutPair struct{ first, second, third layoutPeer }

// Resolve routes from an exact current identity and edge. No route can
// silently substitute for a missing, moved or revoked source.
func (p layoutPair) routes(fingerprint string, edge control.ScreenEdge) (targets [2]layoutPeer) {
	found := false
	n := 0
	for _, member := range [...]layoutPeer{p.first, p.second, p.third} {
		if member.fingerprint == "" {
			continue
		}
		if member.fingerprint == fingerprint && member.edge == edge {
			found = true
			continue
		}
		if n == len(targets) {
			return [2]layoutPeer{}
		}
		targets[n] = member
		n++
	}
	if !found {
		return [2]layoutPeer{}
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
	var pair layoutPair
	for _, target := range []struct {
		fingerprint string
		out         *layoutPeer
	}{{layout.First, &pair.first}, {layout.Second, &pair.second}, {layout.Third, &pair.third}} {
		if target.fingerprint == "" {
			continue
		}
		for _, record := range document.Peers {
			if record.Fingerprint != target.fingerprint || record.RevokedAt != nil {
				continue
			}
			profile, peer, vertical, overlap, err := store.WorkspaceConnectionOverlap(record.Alias, true)
			if err != nil || peer.Fingerprint != target.fingerprint || profile.Fingerprint != target.fingerprint {
				return layoutPair{}, "preview_missing_layout"
			}
			edge := control.ScreenEdge(profile.Edge)
			if vertical != "" {
				edge = control.ScreenEdge(vertical)
			}
			if !edge.Valid() {
				return layoutPair{}, "preview_missing_layout"
			}
			*target.out = layoutPeer{record.Alias, target.fingerprint, edge, profile.Rearm(), overlap}
		}
		if target.out.fingerprint == "" {
			return layoutPair{}, "preview_missing_layout"
		}
	}
	if pair.first.edge == pair.second.edge || pair.third.edge.Valid() && (pair.third.edge == pair.first.edge || pair.third.edge == pair.second.edge) {
		return layoutPair{}, "preview_same_edge"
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
		return localapi.ThreeDeviceResult{Code: code, Layout: layout, FirstEdge: pair.first.edge, SecondEdge: pair.second.edge}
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
	return localapi.ThreeDeviceResult{Code: "ok", Layout: *request.Layout, FirstEdge: pair.first.edge, SecondEdge: pair.second.edge}
}

type boundarySwitch struct {
	done        chan struct{}
	source      layoutPeer
	target      layoutPeer
	pause       func(func()) bool
	gesture     *wininput.BoundaryContinuation
	interrupted func() bool
}

func (observer *sessionObserver) alternatePeers(current productConnection) [2]layoutPeer {
	o := observer.operations
	if o.localAppData == "" || !verticalLayoutSupported() {
		return [2]layoutPeer{}
	}
	layout, err := appsettings.LoadThreeDeviceLayout(o.localAppData)
	if err != nil || !layout.Enabled() {
		return [2]layoutPeer{}
	}
	pair, code := o.layoutPair(layout)
	if code != "ok" {
		return [2]layoutPeer{}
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
			done:   observer.done,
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
func preparedBoundaryTarget(observation peerupdate.WorkspaceInspection, target layoutPeer) bool {
	hints := observation.Capabilities
	remote := target.edge.Opposite()
	return observation.Online && observation.Platform == "windows" && observation.State == "" && hints.InputSwitchReady &&
		remote.Valid() && hints.InputEdge == remote &&
		hints.EdgeProfile == target.overlap.Reversed().Profile(remote)
}

// A boundary is an implicit request. Keep the current session if the target
// is stale, busy or advertises an incompatible return path. Older peers may
// lack edge hints, so retain their explicit second push after connection.
func boundaryAvailable(v peerupdate.WorkspaceInspection, target layoutPeer) bool {
	if !v.Online || v.State != "" {
		return false
	}
	hints := v.Capabilities
	if hints.InputEdge.Valid() {
		if hints.InputEdge != target.edge.Opposite() || (v.Platform == "windows" && !hints.InputSwitchReady) {
			return false
		}
	}
	return hints.EdgeProfile == target.overlap.Reversed().Profile(target.edge.Opposite())
}
