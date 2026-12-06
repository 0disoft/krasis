package productpanel

import (
	"context"
	"errors"
	"github.com/0disoft/krasis/internal/localapi"
	"strings"
	"testing"
)

type releaseClient struct {
	*fakeClient
	refuse   bool
	claimed  bool
	releases int
}

func (c *releaseClient) Runtime(context.Context) (localapi.RuntimeInfo, error) {
	return localapi.RuntimeInfo{Instance: strings.Repeat("a", 32)}, nil
}
func (c *releaseClient) ReleaseClaim(_ context.Context, _, _ string, _ int, _ string, claim bool) (localapi.OperationResult, error) {
	if claim && c.refuse {
		return localapi.OperationResult{Status: "REJECTED", Code: "agent_busy"}, nil
	}
	c.claimed = claim
	code := "release_claimed"
	if !claim {
		c.releases++
		code = "release_released"
	}
	return localapi.OperationResult{Status: "COMPLETED", Code: code}, nil
}

func TestPublicUpdateWaitsForDisconnectedInputAndOnlyLaunchesOnce(t *testing.T) {
	client := &releaseClient{fakeClient: &fakeClient{state: "CONNECTED"}}
	b := NewDesktopLifecycle(context.Background(), func() (Client, error) { return client, nil }, nil, nil)
	launches := 0
	launch := func() error { launches++; return nil }
	revision := strings.Repeat("b", 40)
	if b.ApplyReleaseUpdate(999, revision, launch) || launches != 0 {
		t.Fatal("interrupted active session")
	}
	client.state = "LOCAL"
	if b.ApplyReleaseUpdate(999, revision, func() error { return errors.New("launch failed") }) || b.updateHandedOff || client.claimed || client.releases != 1 {
		t.Fatal("failed launch consumed replacement")
	}
	client.refuse = true
	if b.ApplyReleaseUpdate(999, revision, launch) || launches != 0 {
		t.Fatal("connected through CLI during idle check")
	}
	client.refuse = false
	if !b.ApplyReleaseUpdate(999, revision, launch) || launches != 1 || !b.stopped.Load() || !client.claimed {
		t.Fatal("idle replacement failed")
	}
	if b.ApplyReleaseUpdate(999, revision, launch) || launches != 1 {
		t.Fatal("duplicate public replacement")
	}
}
func TestStandaloneReleaseArgumentsDoNotRequirePeer(t *testing.T) {
	rev := strings.Repeat("a", 40)
	v, err := ParseWorkspaceUpdateLaunch([]string{"--release-build", rev, "--wait-pid", "123"})
	if err != nil || v.Alias != "" || v.Revision != rev || v.WaitPID != 123 {
		t.Fatalf("%+v %v", v, err)
	}
	for _, args := range [][]string{{"--release-build", rev, "--wait-pid", "0"}, {"--release-build", "bad", "--wait-pid", "123"}, {"--release-build", rev}} {
		if _, err = ParseWorkspaceUpdateLaunch(args); err == nil {
			t.Fatal(args)
		}
	}
}

func TestReplacementArgumentsKeepTheActiveFingerprint(t *testing.T) {
	rev := strings.Repeat("a", 40)
	peer := BridgePeer{Alias: "Ubuntu", Fingerprint: strings.Repeat("b", 64)}
	args, err := replacementWorkspaceArgs(rev, "123", peer)
	if err != nil {
		t.Fatal(err)
	}
	v, err := ParseWorkspaceUpdateLaunch(args)
	if err != nil || v.Alias != peer.Alias || v.Fingerprint != peer.Fingerprint || v.Revision != rev || v.WaitPID != 123 {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err := replacementWorkspaceArgs(rev, "123", BridgePeer{Alias: peer.Alias}); err == nil {
		t.Fatal("an active peer must carry its fingerprint")
	}
}

func TestExplicitReleaseUpdatePausesOnceAndRecoversOnLaunchFailure(t *testing.T) {
	for _, successful := range []bool{false, true} {
		fake := &fakeClient{state: "CONNECTED", peers: []localapi.TrustedPeer{{Alias: "peer", Fingerprint: strings.Repeat("a", 64)}}}
		client := &activeReleaseClient{releaseClient: releaseClient{fakeClient: fake}}
		b := NewDesktopLifecycle(t.Context(), func() (Client, error) { return client, nil }, nil, nil)
		launches := 0
		applied := b.ApplyReleaseUpdateNow(localapi.AgentGeneration+1, strings.Repeat("b", 40), func(peer BridgePeer) error {
			launches++
			if peer.Alias != "peer" || peer.Fingerprint != fake.peers[0].Fingerprint {
				t.Fatalf("lost active peer: %+v", peer)
			}
			if fake.state != "LOCAL" || !client.claimed {
				t.Fatal("launch before pausing and claiming the release")
			}
			if !successful {
				return errors.New("replacement did not start")
			}
			return nil
		})
		if applied != successful || fake.disconnects != 1 || launches != 1 {
			t.Fatalf("applied=%v pauses=%d launches=%d", applied, fake.disconnects, launches)
		}
		if !successful && (fake.connects != 1 || client.claimed) {
			t.Fatal("failed launch did not resume the paused peer")
		}
		if successful && fake.connects != 0 {
			t.Fatal("retiring app attempted a second connection")
		}
	}
}

type activeReleaseClient struct{ releaseClient }

func (c *activeReleaseClient) Status(ctx context.Context) (localapi.Status, error) {
	status, err := c.fakeClient.Status(ctx)
	if status.State == "CONNECTED" {
		status.PeerAlias = "peer"
	}
	return status, err
}

type unattendedReleaseClient struct {
	activeReleaseClient
	idle     bool
	attempts int
	peer     string
}

func (c *unattendedReleaseClient) PauseIdleForMaintenance(ctx context.Context, peer string) (localapi.OperationResult, error) {
	c.attempts++
	c.peer = peer
	if !c.idle {
		return localapi.OperationResult{Status: "REJECTED", Code: "idle_maintenance_busy"}, nil
	}
	result, err := c.Disconnect(ctx)
	result.Code = "disconnected"
	return result, err
}

func TestIdleReleaseOnlyPausesAfterAgentApprovalAndKeepsPeer(t *testing.T) {
	for _, launchOK := range []bool{false, true} {
		fp := strings.Repeat("a", 64)
		fake := &fakeClient{state: "CONNECTED", peers: []localapi.TrustedPeer{{Alias: "peer", Fingerprint: fp}}}
		c := &unattendedReleaseClient{activeReleaseClient: activeReleaseClient{releaseClient{fakeClient: fake}}}
		b := NewDesktopLifecycle(t.Context(), func() (Client, error) { return c, nil }, nil, nil)
		launches := 0
		launch := func(peer BridgePeer) error {
			launches++
			if !c.claimed || peer.Fingerprint != fp || fake.state != "LOCAL" {
				t.Fatal("idle handoff did not preserve the pairing and claim the release")
			}
			if !launchOK {
				return errors.New("launch failed")
			}
			return nil
		}
		gen, rev := localapi.AgentGeneration+1, strings.Repeat("b", 40)
		if b.ApplyReleaseUpdateWhenIdle(gen, rev, launch) || c.attempts != 1 || c.peer != fp || fake.disconnects != 0 || launches != 0 {
			t.Fatal("an idle refusal fell back to an ordinary disconnect or launched the update")
		}
		c.idle = true
		if got := b.ApplyReleaseUpdateWhenIdle(gen, rev, launch); got != launchOK || c.attempts != 2 || fake.disconnects != 1 || launches != 1 {
			t.Fatalf("unexpected handoff=%v pauses=%d launches=%d", got, fake.disconnects, launches)
		}
		if !launchOK && (fake.connects != 1 || c.claimed) {
			t.Fatal("failed idle update did not resume the original pairing")
		}
	}
}
