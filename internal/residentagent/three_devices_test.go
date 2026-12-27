//go:build linux || windows

package residentagent

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestThreeDevicePreviewUsesSavedPairForRoundTripViaLocal(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Setenv("XDG_SESSION_TYPE", "wayland")
		t.Setenv("XDG_CURRENT_DESKTOP", "ubuntu:GNOME")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	base, first, second := newFlowNode(t, ctx), newFlowNode(t, ctx), newFlowNode(t, ctx)
	ports := newDeviceFilePorts()
	ports.link(t, base, first, "base", "first", ports.reserve(t).Addr().String())
	ports.link(t, base, second, "base", "second", ports.reserve(t).Addr().String())
	left := deviceFileTestPeer(t, base, "first")
	right := deviceFileTestPeer(t, base, "second")
	o := base.operations
	o.localAppData = t.TempDir()
	starts := make(chan *sessionObserver, 3)
	o.runner = func(ctx context.Context, _ string, observer agent.SupervisorObserver) error {
		current := observer.(*sessionObserver)
		current.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
		starts <- current
		<-ctx.Done()
		return context.Cause(ctx)
	}
	receiveStart := func() *sessionObserver {
		t.Helper()
		select {
		case value := <-starts:
			return value
		case <-ctx.Done():
			t.Fatal("new input session did not start", ctx.Err())
			return nil
		}
	}
	c := deviceFileTestClient(t, base)
	request := localapi.ThreeDeviceRequest{Layout: &appsettings.ThreeDeviceLayout{First: left, Second: right}}
	if got, err := c.ThreeDevices(ctx, request); err != nil || got.Code != "preview_same_edge" {
		t.Fatal("duplicate edge allowed", got, err)
	}
	if _, err := base.pairing.trust.SetConnectionEdge("first", left, "LEFT"); err != nil {
		t.Fatal(err)
	}
	if got, err := c.ThreeDevices(ctx, request); err != nil || got.Code != "ok" || got.FirstEdge != "LEFT" || got.SecondEdge != "RIGHT" {
		t.Fatal(got, err)
	}
	if got, err := c.Connect(localapi.WithPeerFingerprint(ctx, left), "first"); err != nil || got.Code != "connect_started" {
		t.Fatal(got, err)
	}
	current := receiveStart()
	for _, step := range []struct{ from, to, id string }{{"first", "second", right}, {"second", "first", left}} {
		if got, err := c.ThreeDevices(ctx, localapi.ThreeDeviceRequest{Layout: &appsettings.ThreeDeviceLayout{}}); err != nil || got.Code != "preview_disconnect_first" {
			t.Fatal("configuration changed under an active session", got, err)
		}
		prepared, err := prepareProductConnectionMode(base.pairing.identities, base.pairing.trust, step.from, true)
		if err != nil {
			t.Fatal(err)
		}
		target := current.alternatePeers(prepared)[0]
		if err := appsettings.SaveInputShortcuts(o.localAppData, appsettings.InputShortcuts{"1": step.id}); err != nil {
			t.Fatal(err)
		}
		if err := appsettings.SaveShortcutOnly(o.localAppData, true); err != nil {
			t.Fatal(err)
		}
		if len(current.alternatePeers(prepared)) != 0 || o.boundarySwitchTargetCurrent(&boundarySwitch{source: layoutPeer{fingerprint: prepared.peer.CertificateSHA256, edge: prepared.edge}, target: target}) {
			t.Fatal("implicit handoff while shortcut-only")
		}
		if err := appsettings.SaveShortcutOnly(o.localAppData, false); err != nil {
			t.Fatal(err)
		}
		ok := target.edge.Valid()
		if !ok || target.fingerprint != step.id {
			t.Fatal("wrong saved peer", target)
		}
		// An empty authenticated directory must not reach the release gate.
		offline := &Operations{root: ctx, localAppData: o.localAppData, trust: base.pairing.trust, runner: o.runner, updates: &peerupdate.Manager{}, sessionDone: current.done, sessionState: "CONNECTED"}
		trigger := &boundarySwitch{done: current.done, source: layoutPeer{fingerprint: prepared.peer.CertificateSHA256, edge: prepared.edge}, target: target,
			pause: func(func()) bool { t.Fatal("offline target reached release gate"); return false }}
		if got, err := offline.switchInput(ctx, localapi.OperationRequest{PeerAlias: target.alias, Fingerprint: target.fingerprint}, trigger); err != nil || got.Code != "input_switch_busy" || offline.sessionState != "CONNECTED" || offline.sessionDone != current.done {
			t.Fatal(got, err)
		}
		// The runtime refusal must leave the same supervisor and recovery intent.
		got, err := o.switchInput(ctx, localapi.OperationRequest{PeerAlias: target.alias, Fingerprint: target.fingerprint},
			&boundarySwitch{done: current.done, source: layoutPeer{fingerprint: prepared.peer.CertificateSHA256, edge: prepared.edge},
				target: target, pause: func(func()) bool { return false }})
		if err != nil || got.Code != "input_switch_busy" {
			t.Fatal(got, err)
		}
		if resume, err := appsettings.LoadResume(o.localAppData); err != nil || resume.Alias != step.from || resume.ManualStop {
			t.Fatal("denied switch changed recovery intent", resume, err)
		}
		old := current.done
		current.routeBoundary(prepared, target, func(stop func()) bool { stop(); return true }, control.BoundaryConfig{}, control.BoundaryIntent{}, nil)
		current = receiveStart()
		select {
		case <-old:
		default:
			t.Fatal("old input session still owns native resources")
		}
		if status, err := c.WorkspaceStatusV6(ctx); err != nil || status.State != "CONNECTED" || status.PeerAlias != step.to ||
			status.InputSwitch == nil || *status.InputSwitch != (localapi.InputSwitchStatus{Target: step.id, Phase: localapi.SwitchConnected}) {
			t.Fatal(status, err)
		}
	}
	if _, err := c.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := c.ThreeDevices(ctx, localapi.ThreeDeviceRequest{Layout: &appsettings.ThreeDeviceLayout{}}); err != nil || got.Code != "ok" || got.Layout.Enabled() {
		t.Fatal(got, err)
	}
	if _, err := c.Connect(localapi.WithPeerFingerprint(ctx, right), "second"); err != nil {
		t.Fatal(err)
	}
	prepared, err := prepareProductConnectionMode(base.pairing.identities, base.pairing.trust, "second", true)
	if err != nil {
		t.Fatal(err)
	}
	// Use the running ordinary connection without re-enabling either edge route.
	o.mu.Lock()
	disabled := &sessionObserver{operations: o, done: o.sessionDone}
	o.mu.Unlock()
	if len(disabled.alternatePeers(prepared)) != 0 {
		t.Fatal("disabled preview armed the alternate edge")
	}
}

func TestPreparedBoundaryTargetRequiresMatchingRecentWindowsHints(t *testing.T) {
	target := layoutPeer{
		edge:    control.ScreenEdgeTop,
		overlap: control.EdgeOverlap{Local: control.EdgeSpan{Start: 15, End: 70}, Remote: control.EdgeSpan{Start: 20, End: 90}},
	}
	good := peerupdate.WorkspaceInspection{Online: true, Platform: "windows", Capabilities: peerupdate.PeerCapabilities{
		InputSwitchReady: true, InputEdge: control.ScreenEdgeBottom,
		EdgeProfile: target.overlap.Reversed().Profile(control.ScreenEdgeBottom),
	}}
	if !preparedBoundaryTarget(good, target) {
		t.Fatal("rejected complementary edge and segment")
	}
	for name, change := range map[string]func(*peerupdate.WorkspaceInspection){
		"stale status": func(v *peerupdate.WorkspaceInspection) { v.Online = false },
		"old peer": func(v *peerupdate.WorkspaceInspection) {
			v.Capabilities.InputEdge = ""
			v.Capabilities.InputSwitchReady = false
		},
		"portal approval": func(v *peerupdate.WorkspaceInspection) {
			v.Platform = "ubuntu"
			v.State = peerupdate.InputWaitingPermission
		},
		"approval expired":   func(v *peerupdate.WorkspaceInspection) { v.State = peerupdate.InputPermissionExpired },
		"remote busy":        func(v *peerupdate.WorkspaceInspection) { v.Capabilities.InputSwitchReady = false },
		"same edge":          func(v *peerupdate.WorkspaceInspection) { v.Capabilities.InputEdge = control.ScreenEdgeTop },
		"different segments": func(v *peerupdate.WorkspaceInspection) { v.Capabilities.EdgeProfile = "" },
	} {
		t.Run(name, func(t *testing.T) {
			observed := good
			change(&observed)
			if preparedBoundaryTarget(observed, target) {
				t.Fatal("non-matching peer was prepared")
			}
		})
	}
}

func TestBoundaryAvailability(t *testing.T) {
	target := layoutPeer{edge: control.ScreenEdgeLeft}
	v := peerupdate.WorkspaceInspection{Online: true, Platform: "ubuntu"}
	if !boundaryAvailable(v, target) {
		t.Fatal("older online peer needs second push")
	}
	v.Capabilities.InputEdge = control.ScreenEdgeRight
	if !boundaryAvailable(v, target) {
		t.Fatal("reciprocal Ubuntu placement")
	}
	v.Platform = "windows"
	if boundaryAvailable(v, target) {
		t.Fatal("busy Windows peer")
	}
	v.Capabilities.InputSwitchReady = true
	if !boundaryAvailable(v, target) {
		t.Fatal("ready Windows peer")
	}
	for _, change := range []func(*peerupdate.WorkspaceInspection){
		func(x *peerupdate.WorkspaceInspection) { x.Online = false },
		func(x *peerupdate.WorkspaceInspection) { x.State = peerupdate.InputSendReceive },
		func(x *peerupdate.WorkspaceInspection) { x.Capabilities.InputEdge = control.ScreenEdgeTop },
		func(x *peerupdate.WorkspaceInspection) { x.Capabilities.EdgeProfile = "RIGHT:5:85:10:90" },
	} {
		bad := v
		change(&bad)
		if boundaryAvailable(bad, target) {
			t.Fatal(bad)
		}
	}
}

func TestFourDeviceRoutesCheckEverySourceAndEdge(t *testing.T) {
	a := layoutPeer{fingerprint: "a", edge: "LEFT"}
	b := layoutPeer{fingerprint: "b", edge: "TOP"}
	c := layoutPeer{fingerprint: "c", edge: "RIGHT"}
	p := layoutPair{a, b, c}
	if len((layoutPair{a, b, a}).routes("a", a.edge)) != 0 {
		t.Fatal("duplicate source")
	}
	for _, tc := range []struct {
		source        layoutPeer
		first, second layoutPeer
	}{{a, b, c}, {b, a, c}, {c, a, b}} {
		if got := p.routes(tc.source.fingerprint, tc.source.edge); len(got) != 2 || got[0] != tc.first || got[1] != tc.second {
			t.Fatal(got)
		}
		if got := p.routes(tc.source.fingerprint, tc.first.edge); len(got) != 0 {
			t.Fatal("stale source", got)
		}
	}
}

func TestFourDeviceLayoutRequiresSupportedHostAndUniqueEdges(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	base := newFlowNode(t, ctx)
	base.operations.localAppData = t.TempDir()
	ports := newDeviceFilePorts()
	var ids []string
	for _, alias := range []string{"first", "second", "third"} {
		ports.link(t, base, newFlowNode(t, ctx), "base", alias, ports.reserve(t).Addr().String())
		ids = append(ids, deviceFileTestPeer(t, base, alias))
	}
	layout := appsettings.ThreeDeviceLayout{First: ids[0], Second: ids[1], Third: ids[2]}
	c := deviceFileTestClient(t, base)
	request := localapi.ThreeDeviceRequest{Layout: &layout}
	got, err := c.ThreeDevices(ctx, request)
	if runtime.GOOS != "windows" {
		if err == nil && got.Code == "ok" {
			t.Fatal("unsupported host accepted four PCs")
		}
		return
	}
	if err != nil || got.Code != "preview_same_edge" {
		t.Fatal(got, err)
	}
	if _, err := base.pairing.trust.SetConnectionEdge("first", ids[0], "LEFT"); err != nil {
		t.Fatal(err)
	}
	if _, err := base.pairing.trust.SetWorkspaceVerticalEdge("third", ids[2], "TOP"); err != nil {
		t.Fatal(err)
	}
	if got, err = c.ThreeDevices(ctx, request); err != nil || got.Code != "ok" || !got.FourAvailable {
		t.Fatal(got, err)
	}
	if got, err = c.ThreeDevices(ctx, localapi.ThreeDeviceRequest{}); err != nil || got.Layout != layout {
		t.Fatal(got, err)
	}
}

func TestBoundaryPreviewMatchesBothSwitchDecisions(t *testing.T) {
	for _, edge := range []control.ScreenEdge{"LEFT", "RIGHT", "TOP", "BOTTOM"} {
		target := layoutPeer{edge: edge, overlap: control.EdgeOverlap{Local: control.EdgeSpan{Start: 5, End: 65}, Remote: control.EdgeSpan{Start: 20, End: 90}}}
		good := peerupdate.WorkspaceInspection{Online: true, Platform: "windows", Capabilities: peerupdate.PeerCapabilities{InputEdge: edge.Opposite(), InputSwitchReady: true, EdgeProfile: target.overlap.Reversed().Profile(edge.Opposite())}}
		check := func(v peerupdate.WorkspaceInspection, reason string, available, prepared bool) {
			t.Helper()
			if boundaryReason(v, target) != reason || boundaryAvailable(v, target) != available || preparedBoundaryTarget(v, target) != prepared {
				t.Fatal(edge, reason, v)
			}
		}
		check(good, "prepared", true, true)
		v := good
		v.Online = false
		check(v, "offline", false, false)
		v = good
		v.Capabilities.InputEdge = edge
		check(v, "direction", false, false)
		v = good
		v.Capabilities.EdgeProfile = target.overlap.Profile(edge.Opposite())
		check(v, "overlap", false, false)
		v = good
		v.State = peerupdate.InputWaitingPermission
		check(v, "permission", false, false)
		v.State = peerupdate.InputSendReceive
		check(v, "busy", false, false)
		v = good
		v.Capabilities.InputSwitchReady = false
		check(v, "windows_wait", false, false)
		v.Platform = "ubuntu"
		check(v, "second_push", true, false)
		v.Capabilities.InputEdge = ""
		check(v, "legacy", true, false)
	}
}
