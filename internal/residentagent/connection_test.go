package residentagent

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/productcli"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
)

func TestConnectionCLIThroughAuthenticatedResidentAPI(t *testing.T) {
	now := time.Now().UTC()
	paths, identity, _, err := productidentity.BootstrapWindows(t.TempDir(), now)
	if err != nil {
		t.Fatal(err)
	}
	trust, err := truststore.New(paths.Trust)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trust.Import(transport.AuthenticatedPeerContext{CertificateSHA256: strings.Repeat("a", 64), Role: transport.AuthenticatedPeerListener}, "peer", false, now); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	operations, err := New(ctx, identity.Public(), func(ctx context.Context, _ string, _ agent.SupervisorObserver) error {
		<-ctx.Done()
		return context.Cause(ctx)
	}, nil, trust)
	if err != nil {
		t.Fatal(err)
	}
	operations.updates = &peerupdate.Manager{}
	server, err := localapi.Listen(paths.Control, operations)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		shutdown, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		if err := server.Close(shutdown); err != nil {
			t.Error(err)
		}
		if err := operations.Close(shutdown); err != nil {
			t.Error(err)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	for _, test := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"connection", "show", "peer"}, productcli.ExitUnsafeState, "connection_not_configured"},
		{[]string{"connection", "set", "peer", "192.168.1.2:4567", "RIGHT"}, productcli.ExitOK, "connection_saved"},
		{[]string{"connection", "show", "peer", "--json"}, productcli.ExitOK, `"edge":"RIGHT"`},
		{[]string{"connection", "set", "missing", "192.168.1.2:4567", "LEFT"}, productcli.ExitUnsafeState, "peer_not_found"},
	} {
		var stdout, stderr bytes.Buffer
		args := append([]string{"--control-dir", paths.Control}, test.args...)
		code := productcli.Run(ctx, args, &stdout, &stderr, t.TempDir())
		if code != test.code || !strings.Contains(stdout.String(), test.want) || stderr.Len() != 0 {
			t.Fatalf("CLI %v: %d %s %s", test.args, code, stdout.String(), stderr.String())
		}
	}
	client, err := localapi.OpenClient(paths.Control)
	if err != nil {
		t.Fatal(err)
	}
	edgeRequest := localapi.ConnectionRequest{Action: "SET_EDGE", PeerAlias: "peer", Fingerprint: strings.Repeat("a", 64), Edge: "LEFT"}
	edited, err := client.Connection(ctx, edgeRequest)
	if err != nil || edited.Code != "connection_saved" || edited.Profile == nil || edited.Profile.Edge != "LEFT" || edited.Profile.Address != "192.168.1.2:4567" {
		t.Fatalf("edge API: %+v %v", edited, err)
	}
	boundaryRead := localapi.ConnectionRequest{Action: "SHOW_WORKSPACE_BOUNDARY", PeerAlias: "peer", Fingerprint: edgeRequest.Fingerprint}
	checked, err := client.Connection(ctx, boundaryRead)
	if err != nil || checked.Boundary == nil || checked.Boundary.Reason != "offline" || checked.Code != "connection_loaded" || *checked.Profile != *edited.Profile {
		t.Fatal(checked, err)
	}
	boundaryRead.Fingerprint = strings.Repeat("b", 64)
	if wrong, err := client.Connection(ctx, boundaryRead); err != nil || wrong.Status != "REJECTED" || wrong.Boundary != nil {
		t.Fatal(wrong, err)
	}
	boundaryRead.Action, boundaryRead.Fingerprint = "SHOW_WORKSPACE_OVERLAP", edgeRequest.Fingerprint
	if old, err := client.Connection(ctx, boundaryRead); err != nil || old.Boundary != nil || *old.Profile != *edited.Profile {
		t.Fatal(old, err)
	}
	t.Setenv("KRASIS_EXPERIMENTAL_VERTICAL", "")
	vertical := localapi.ConnectionRequest{Action: "SET_WORKSPACE_EDGE", PeerAlias: "peer", Fingerprint: edgeRequest.Fingerprint, Edge: "BOTTOM"}
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	t.Setenv("XDG_CURRENT_DESKTOP", "ubuntu:GNOME")
	if verticalLayoutSupported() {
		read := localapi.ConnectionRequest{Action: "SHOW_WORKSPACE_LAYOUT", PeerAlias: "peer", Fingerprint: vertical.Fingerprint}
		initial, err := client.Connection(ctx, read)
		if err != nil || !initial.VerticalAvailable || initial.WorkspaceEdge != "" || initial.Profile == nil || initial.Profile.Edge != "LEFT" {
			t.Fatal("app options unavailable or vertical selected without opt-in", initial, err)
		}
		placed, err := client.Connection(ctx, vertical)
		if err != nil || placed.WorkspaceEdge != "BOTTOM" || !placed.VerticalAvailable || placed.Profile.Edge != "LEFT" {
			t.Fatal("mixed profile or preview write failed", placed, err)
		}
		present, err := client.Connection(ctx, read)
		if err != nil || present.WorkspaceEdge != "BOTTOM" {
			t.Fatal(present, err)
		}
		read.Fingerprint = strings.Repeat("b", 64)
		unknown, err := client.Connection(ctx, read)
		if err != nil || unknown.Code != "peer_not_found" || unknown.Profile != nil || unknown.WorkspaceEdge != "" {
			t.Fatal(unknown, err)
		}
		overlap := control.EdgeOverlap{Local: control.EdgeSpan{Start: 16, End: 76}, Remote: control.EdgeSpan{Start: 33, End: 93}}
		set := localapi.ConnectionRequest{Action: "SET_WORKSPACE_OVERLAP", PeerAlias: "peer", Fingerprint: vertical.Fingerprint, Overlap: &overlap}
		wrongPin := set
		wrongPin.Fingerprint = strings.Repeat("b", 64)
		if got, err := client.Connection(ctx, wrongPin); err != nil || got.Code != "peer_not_found" || got.Overlap != nil {
			t.Fatal("partial write ignored the selected peer's pin", got, err)
		}
		saved, err := client.Connection(ctx, set)
		if err != nil || saved.Code != "connection_saved" || saved.WorkspaceEdge != "BOTTOM" || !saved.OverlapAvailable || saved.Overlap == nil || *saved.Overlap != overlap || *saved.Profile != *placed.Profile {
			t.Fatal("partial save altered arrangement or profile", saved, err)
		}
		got, err := client.Connection(ctx, localapi.ConnectionRequest{Action: "SHOW_WORKSPACE_OVERLAP", PeerAlias: "peer", Fingerprint: vertical.Fingerprint})
		if err != nil || got.Overlap == nil || *got.Overlap != overlap {
			t.Fatal("partial segment did not persist", got, err)
		}
		placement, hint := trust.WorkspaceLayoutHints(vertical.Fingerprint)
		if placement != "BOTTOM" || hint != "BOTTOM:16:76:33:93" {
			t.Fatal("inconsistent peer hint", placement, hint)
		}
		cleared, err := client.Connection(ctx, localapi.ConnectionRequest{Action: "SET_WORKSPACE_OVERLAP", PeerAlias: "peer", Fingerprint: vertical.Fingerprint, Overlap: &control.EdgeOverlap{}})
		if err != nil || cleared.Overlap == nil || cleared.Overlap.Enabled() || cleared.WorkspaceEdge != "BOTTOM" {
			t.Fatal("fallback did not preserve arrangement", cleared, err)
		}
		legacy, err := client.Connection(ctx, localapi.ConnectionRequest{Action: "SHOW", PeerAlias: "peer"})
		if err != nil || legacy.VerticalAvailable || legacy.WorkspaceEdge != "" || legacy.Overlap != nil || legacy.Profile.Edge != "LEFT" {
			t.Fatal(legacy, err)
		}
	} else {
		disabled, err := client.Connection(ctx, vertical)
		if err != nil || disabled.Code != "vertical_layout_unavailable" || disabled.Profile != nil {
			t.Fatal("unsupported host accepted an app selection", disabled, err)
		}
	}
	if _, err := operations.Connect(ctx, localapi.OperationRequest{PeerAlias: "peer"}); err != nil {
		t.Fatal(err)
	}
	if got, err := client.Connection(ctx, localapi.ConnectionRequest{
		Action: "SET_WORKSPACE_OVERLAP", PeerAlias: "peer", Fingerprint: edgeRequest.Fingerprint, Overlap: &control.EdgeOverlap{},
	}); err != nil || got.Code != "active_session_requires_disconnect" {
		t.Fatal("changed the overlap during a live connection", got, err)
	}
	request := localapi.ConnectionRequest{SchemaVersion: localapi.ConnectionSchemaVersion, Action: "SET", PeerAlias: "peer", Address: "192.168.1.3:4567", Edge: "LEFT"}
	result, err := operations.Connection(ctx, request)
	if err != nil || result.Code != "active_session_requires_disconnect" {
		t.Fatalf("active update: %+v %v", result, err)
	}
	profile, err := trust.Connection("peer")
	if err != nil || profile.Edge != "LEFT" {
		t.Fatalf("active profile changed: %+v %v", profile, err)
	}
	vertical.Edge = "TOP"
	active, err := client.Connection(ctx, vertical)
	if err != nil || active.Code != "active_session_requires_disconnect" {
		t.Fatal(active, err)
	}
	edgeRequest.Edge = "RIGHT"
	blocked, err := client.Connection(ctx, edgeRequest)
	if err != nil || blocked.Code != "active_session_requires_disconnect" {
		t.Fatalf("active edge write: %+v %v", blocked, err)
	}
	rearmRequest := localapi.ConnectionRequest{Action: "SET_REARM", PeerAlias: "peer", Fingerprint: strings.Repeat("a", 64), RearmDistance: 64}
	blocked, err = client.Connection(ctx, rearmRequest)
	if err != nil || blocked.Code != "active_session_requires_disconnect" {
		t.Fatal("active rearm accepted")
	}
	if _, err = client.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	rearmed, err := client.Connection(ctx, rearmRequest)
	if err != nil || rearmed.Profile == nil || rearmed.Profile.Rearm() != 64 || rearmed.Profile.Edge != "LEFT" || rearmed.Profile.Address != "192.168.1.2:4567" {
		t.Fatalf("rearm API: %+v %v", rearmed, err)
	}
}

func TestConfirmNetworkPreservesSessionAndOnlyWakesSelectedListener(t *testing.T) {
	now := time.Now().UTC()
	paths, _, _, err := productidentity.BootstrapWindows(t.TempDir(), now)
	if err != nil {
		t.Fatal(err)
	}
	trust, err := truststore.New(paths.Trust)
	if err != nil {
		t.Fatal(err)
	}
	fp := strings.Repeat("a", 64)
	if _, err = trust.Import(transport.AuthenticatedPeerContext{CertificateSHA256: fp, Role: transport.AuthenticatedPeerConnector}, "peer", false, now); err != nil {
		t.Fatal(err)
	}
	profile, err := trust.SetConnection("peer", truststore.ConnectionSettings{Address: "192.168.5.9:45872", Edge: "RIGHT", RearmDistance: 128})
	if err != nil {
		t.Fatal(err)
	}
	wake := 0
	o := Operations{trust: trust, root: context.Background(), sessionDone: make(chan struct{}), sessionState: "RECONNECTING", listenerStage: "address_listener_bind_failed", peerAlias: "peer", sessionFingerprint: fp, sessionOutcome: &sessionOutcome{retryNetwork: func() { wake++ }}}
	r := localapi.ConnectionRequest{SchemaVersion: localapi.ConnectionSchemaVersion, Action: "CONFIRM_NETWORK", PeerAlias: "peer", Fingerprint: fp}
	if !r.Valid() {
		t.Fatal("invalid confirmation request")
	}
	nic := net.Interface{Index: 2, Flags: net.FlagUp, Name: "test", HardwareAddr: net.HardwareAddr{2, 3, 4, 5, 6, 7}}
	apply := func() localapi.ConnectionResult {
		return o.confirmAdapter(r, localapi.ConnectionResult{Status: "REJECTED"}, func() ([]net.Interface, error) { return []net.Interface{nic}, nil }, func(*net.Interface) ([]net.Addr, error) {
			return []net.Addr{&net.IPNet{IP: net.ParseIP("192.168.5.27"), Mask: net.CIDRMask(24, 32)}}, nil
		})
	}
	o.manualStop = true
	if apply().Status != "REJECTED" {
		t.Fatal("manual stop ignored")
	}
	o.manualStop = false
	o.sessionState = "CONNECTED"
	if apply().Status != "REJECTED" {
		t.Fatal("changed a live connection")
	}
	o.sessionState = "RECONNECTING"
	r.Fingerprint = strings.Repeat("b", 64)
	if apply().Status != "REJECTED" || wake != 0 {
		t.Fatal("stale target accepted")
	}
	r.Fingerprint = fp
	if apply().Status != "COMPLETED" || wake != 1 {
		t.Fatal("expected one wake", wake)
	}
	if _, err := trust.ListenerHint("peer", profile, nil); err != nil {
		t.Fatal(err)
	}
	if after, err := trust.Connection("peer"); err != nil || after != profile {
		t.Fatal("address changed before successful bind", after, err)
	}
}
