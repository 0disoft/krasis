package productpanel

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
)

type outcomeClient struct {
	*resumeTestClient
	input           localapi.WorkspaceInput
	runtimeReads    int
	changesInstance bool
}

func (c *outcomeClient) Runtime(context.Context) (localapi.RuntimeInfo, error) {
	c.runtimeReads++
	i := c.info
	if c.changesInstance && c.runtimeReads%2 == 0 {
		i.Instance = "replacement"
	}
	return i, nil
}
func (c *outcomeClient) WorkspaceStatusV3(ctx context.Context) (localapi.Status, error) {
	s, err := c.Status(ctx)
	s.WorkspaceInput = &c.input
	return s, err
}

func updateObservationTest(t *testing.T) (*UpdateObservation, *outcomeClient, time.Time) {
	t.Helper()
	_, base, now := newResumeTest(t, nil)
	base.info.Instance = "original"
	return &UpdateObservation{}, &outcomeClient{resumeTestClient: base}, now
}

func TestUpdateObservationDistinguishesInstallPermissionAndReconnect(t *testing.T) {
	o, c, now := updateObservationTest(t)
	pin := c.peers[0].Fingerprint
	revision := c.info.Build
	o.Begin(revision, WorkspaceUpdateLaunch{Alias: "B", Fingerprint: pin}, appsettings.Resume{}, nil, now)
	open := func() (Client, error) { return c, nil }
	ctx := context.Background()
	refresh := func(want string) {
		t.Helper()
		bridge := NewDesktopBridge(ctx, open)
		if got := o.Project(ctx, open, bridge.Refresh(), now).UpdateOutcome; got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	c.info.Generation--
	c.state = "CONNECTED"
	refresh("VERIFYING_AGENT")
	c.info.Generation++
	c.info.Build = strings.Repeat("1", 40)
	refresh("VERIFYING_AGENT")
	c.info.Build, c.state = revision, "LOCAL"
	refresh("RECONNECTING")
	c.state = "RECONNECTING"
	c.input.State = "WAITING_PERMISSION"
	refresh("WAITING_PERMISSION_LOCAL")
	c.input = localapi.WorkspaceInput{Peers: map[string]localapi.WorkspacePeerInput{pin: {State: "WAITING_PERMISSION"}}}
	refresh("WAITING_PERMISSION_PEER")
	c.input, c.state = localapi.WorkspaceInput{}, "CONNECTED"
	c.changesInstance, c.runtimeReads = true, 0
	refresh("OUTCOME_UNKNOWN")
	c.changesInstance = false
	refresh("RECONNECTED")
	count := c.runtimeReads
	now = now.Add(outcomeDisplayWindow)
	refresh("")
	if c.connects != 0 || c.disconnects != 0 || c.runtimeReads != count {
		t.Fatalf("observation wrote to the agent or made runtime calls after completion: %+v", c)
	}
}

func TestUpdateObservationRejectsChangedTrust(t *testing.T) {
	for _, peers := range [][]localapi.TrustedPeer{
		{{Alias: "B", Fingerprint: strings.Repeat("2", 64)}},
		{{Alias: "B", Fingerprint: strings.Repeat("b", 64)}, {Alias: "B", Fingerprint: strings.Repeat("2", 64)}},
		{{Alias: "B", Fingerprint: strings.Repeat("b", 64), Revoked: true}},
	} {
		o, c, now := updateObservationTest(t)
		o.Begin(c.info.Build, WorkspaceUpdateLaunch{Alias: "B", Fingerprint: c.peers[0].Fingerprint}, appsettings.Resume{}, nil, now)
		c.state, c.peers = "CONNECTED", peers
		got := o.Project(context.Background(), func() (Client, error) { return c, nil }, BridgeSnapshot{State: "CONNECTED"}, now)
		if got.UpdateOutcome != "NOT_RESUMED" || c.connects != 0 {
			t.Fatalf("false proof or reconnect sent: %+v", got)
		}
	}
}

func TestUpdateObservationSavedIntentAndDeadline(t *testing.T) {
	for _, tt := range []struct {
		name, state, stop, want string
		saved                   appsettings.Resume
		loadErr                 error
		elapsed                 time.Duration
		staleAgent, explicit    bool
	}{
		{name: "manual stop", state: "CONNECTED", saved: appsettings.Resume{ManualStop: true, Alias: "B"}, want: "NO_SAVED_CONNECTION"},
		{name: "unknown intent", state: "LOCAL", loadErr: errors.New("load failed"), want: "OUTCOME_UNKNOWN"},
		{name: "explicit action", state: "CONNECTED", saved: appsettings.Resume{Alias: "B"}, explicit: true},
		{name: "auto", state: "CONNECTED", saved: appsettings.Resume{Alias: "B"}, want: "RECONNECTED"},
		{name: "permission expired", state: "LOCAL", stop: localapi.StopReasonInputPermissionExpired, saved: appsettings.Resume{Alias: "B"}, want: "PERMISSION_EXPIRED"},
		{name: "agent not verified", state: "LOCAL", staleAgent: true, elapsed: 91 * time.Second, want: "AGENT_UNVERIFIED"},
		{name: "reconnect not verified", state: "LOCAL", elapsed: 91 * time.Second, saved: appsettings.Resume{Alias: "B"}, want: "OUTCOME_UNKNOWN"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o, c, now := updateObservationTest(t)
			o.Begin(c.info.Build, WorkspaceUpdateLaunch{}, tt.saved, tt.loadErr, now)
			if tt.staleAgent {
				c.info.Generation--
			}
			if tt.explicit {
				o.Supersede()
			}
			c.state, c.stopReason = tt.state, tt.stop
			open := func() (Client, error) { return c, nil }
			bridge := NewDesktopBridge(context.Background(), open)
			got := o.Project(context.Background(), open, bridge.Refresh(), now.Add(tt.elapsed))
			if got.UpdateOutcome != tt.want || c.connects != 0 || c.disconnects != 0 {
				t.Fatalf("got %q, want %q (details %+v)", got.UpdateOutcome, tt.want, got)
			}
		})
	}
}

func TestUpdateOutcomeWorksWithCachedWindowsLifecycle(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	c.info.Instance = "workspace-agent"
	b.UpdateObservation.Begin(c.info.Build, WorkspaceUpdateLaunch{Alias: "B", Fingerprint: c.peers[0].Fingerprint}, appsettings.Resume{}, nil, now)
	b.tick(now)
	if got := b.Refresh(); got.UpdateOutcome != "RECONNECTING" || c.connects != 1 {
		t.Fatalf("update action or progress: %+v (connect calls %d)", got, c.connects)
	}
	c.state = "CONNECTED"
	b.tick(now.Add(2 * time.Second))
	if got := b.Refresh(); got.UpdateOutcome != "RECONNECTED" || c.connects != 1 {
		t.Fatalf("update outcome or extra reconnect: %+v (connect calls %d)", got, c.connects)
	}
}

func TestUpdateObservationShowsAuthenticatedPeerPermissionExpiry(t *testing.T) {
	for _, tc := range []struct {
		name, state, localPermission, want string
		staleAgent                         bool
	}{
		{name: "local after peer expiry", state: "LOCAL", want: "PERMISSION_EXPIRED_PEER"},
		{name: "connecting after peer expiry", state: "CONNECTING", want: "PERMISSION_EXPIRED_PEER"},
		{name: "reconnecting after peer expiry", state: "RECONNECTING", want: "PERMISSION_EXPIRED_PEER"},
		{name: "local prompt takes precedence", state: "RECONNECTING", localPermission: "WAITING_PERMISSION", want: "WAITING_PERMISSION_LOCAL"},
		{name: "old agent cannot prove expiry", state: "RECONNECTING", staleAgent: true, want: "RECONNECTING"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, c, now := updateObservationTest(t)
			pin := c.peers[0].Fingerprint
			o.Begin(c.info.Build, WorkspaceUpdateLaunch{}, appsettings.Resume{Alias: "B", Fingerprint: pin}, nil, now)
			open := func() (Client, error) { return c, nil }
			ctx := context.Background()
			bridge := NewDesktopBridge(ctx, open)
			if got := o.Project(ctx, open, bridge.Refresh(), now); got.UpdateOutcome != "RECONNECTING" {
				t.Fatalf("new build was not observed: %+v", got)
			}
			if tc.staleAgent {
				c.info.Generation--
			}
			c.state = tc.state
			c.input = localapi.WorkspaceInput{
				State: tc.localPermission,
				Peers: map[string]localapi.WorkspacePeerInput{pin: {State: "PERMISSION_EXPIRED"}},
			}
			got := o.Project(ctx, open, bridge.Refresh(), now)
			if got.UpdateOutcome != tc.want || c.connects != 0 || c.disconnects != 0 {
				t.Fatalf("got %q, want %q, or observation issued an operation: %+v", got.UpdateOutcome, tc.want, got)
			}
		})
	}
}

func TestUpdateHistoryRequiresVerifiedReconnect(t *testing.T) {
	for _, manual := range []bool{false, true} {
		base := t.TempDir()
		o, c, _ := updateObservationTest(t)
		now := time.Now()
		o.Begin(c.info.Build, WorkspaceUpdateLaunch{Alias: "B", Fingerprint: c.peers[0].Fingerprint}, appsettings.Resume{}, nil, now)
		o.TrackHistory(base)
		open := func() (Client, error) { return c, nil }
		c.state = "CONNECTED"
		c.info.Generation--
		project := func() { o.Project(t.Context(), open, NewDesktopBridge(t.Context(), open).Refresh(), time.Now()) }
		project()
		rows, err := appsettings.UpdateHistory(base)
		if err != nil || len(rows) != 1 || rows[0].Finished != 0 {
			t.Fatal(rows, err)
		}
		want := "RECONNECTED"
		if manual {
			o.Supersede()
			want = "SUPERSEDED"
		}
		c.info.Generation++
		project()
		rows, err = appsettings.UpdateHistory(base)
		if err != nil || len(rows) != 1 || rows[0].Result != want || rows[0].Finished == 0 {
			t.Fatal(rows, err)
		}
	}
}

type pinnedOutcome struct {
	*outcomeClient
	pin string
}

func (c *pinnedOutcome) WorkspaceStatusV3(ctx context.Context) (localapi.Status, error) {
	s, err := c.outcomeClient.WorkspaceStatusV3(ctx)
	s.ActiveFingerprint = c.pin
	return s, err
}
func TestUpdateProofBoundToAgentAndActivePeer(t *testing.T) {
	o, c, now := updateObservationTest(t)
	pin := c.peers[0].Fingerprint
	c.state = "CONNECTED"
	client := &pinnedOutcome{c, strings.Repeat("d", 64)}
	open := func() (Client, error) { return client, nil }
	o.Begin(c.info.Build, WorkspaceUpdateLaunch{Alias: "B", Fingerprint: pin}, appsettings.Resume{}, nil, now)
	refresh := func() BridgeSnapshot {
		ctx := context.Background()
		return o.Project(ctx, open, NewDesktopBridge(ctx, open).Refresh(), now)
	}
	if v := refresh(); v.RecoveredInstance != "" || v.UpdateOutcome == "RECONNECTED" {
		t.Fatal("alias credited to another device", v.UpdateOutcome)
	}
	client.pin = pin
	if v := refresh(); v.RecoveredInstance != c.info.Instance {
		t.Fatal(v.UpdateOutcome, v.ActiveFingerprint)
	}
	for _, other := range []string{"", strings.Repeat("d", 64)} {
		client.pin = other
		if v := refresh(); v.UpdateOutcome != "" || v.RecoveredInstance != "" {
			t.Fatal("cached success leaked to unknown or different peer", v.UpdateOutcome)
		}
	}
	client.pin = pin
	c.state = "RECONNECTING"
	if v := refresh(); v.UpdateOutcome != "" || v.RecoveredInstance != "" {
		t.Fatal("stale success during reconnect")
	}
	c.state = "CONNECTED"
	now = now.Add(outcomeDisplayWindow)
	if v := refresh(); v.RecoveredInstance != c.info.Instance || v.UpdateOutcome != "" {
		t.Fatal("proof lost with banner")
	}
	client.pin = ""
	if v := refresh(); v.RecoveredInstance != "" {
		t.Fatal("missing identity")
	}
}
