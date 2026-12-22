package residentagent

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/wininput"
)

func TestInputSwitchProjectsAuthenticatedPeerApprovalAndIgnoresPreviousExpiry(t *testing.T) {
	exercisePeerApproval(t, false)
}

func TestInputSwitchBoundsPendingPeerApprovalWithoutExpiryReport(t *testing.T) {
	exercisePeerApproval(t, true)
}

func exercisePeerApproval(t *testing.T, stillWaitingAtLimit bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	base, peer := newFlowNode(t, ctx), newFlowNode(t, ctx)
	for _, node := range []flowNode{base, peer} {
		manager, err := peerupdate.Open(filepath.Dir(node.control), localapi.AgentGeneration)
		if err != nil {
			t.Fatal(err)
		}
		node.operations.updates = manager
		manager.PeerInputState = node.operations.peerInputObservation
		defer manager.Close()
	}
	ports := newDeviceFilePorts(base)
	ports.link(t, base, peer, "base", "peer", ports.reserve(t).Addr().String())
	ports.start(t, ctx)
	peerID, baseID := deviceFileTestPeer(t, base, "peer"), deviceFileTestPeer(t, peer, "base")
	allowExpiry := make(chan struct{})
	base.operations.runner = func(ctx context.Context, alias string, observer agent.SupervisorObserver) error {
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorAcquiring})
		<-ctx.Done()
		return context.Cause(ctx)
	}
	peer.operations.runner = func(ctx context.Context, alias string, observer agent.SupervisorObserver) error {
		observer.(*sessionObserver).ObserveInputPermission(baseID, true)
		select {
		case <-allowExpiry:
			observer.(*sessionObserver).ObserveInputPermission(baseID, false)
			return wininput.ErrWaylandPermissionExpired
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	baseClient, peerClient := deviceFileTestClient(t, base), deviceFileTestClient(t, peer)
	start := func() {
		t.Helper()
		if got, err := baseClient.SwitchInput(localapi.WithPeerFingerprint(ctx, peerID), "peer"); err != nil || got.Code != "connect_started" {
			t.Fatal(got, err)
		}
	}
	check := func(phase localapi.InputSwitchPhase, reason localapi.InputSwitchReason) bool {
		t.Helper()
		status, err := baseClient.WorkspaceStatusV6(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return status.InputSwitch != nil &&
			*status.InputSwitch == (localapi.InputSwitchStatus{Target: peerID, Phase: phase, Reason: reason})
	}
	start()
	if got, err := peerClient.Connect(localapi.WithPeerFingerprint(ctx, baseID), "base"); err != nil || got.Code != "connect_started" {
		t.Fatal(got, err)
	}
	waitDeviceFile(t, ctx, "authenticated peer permission waiting", func() bool {
		return check(localapi.SwitchWaitingPeerPermission, "")
	})
	o := base.operations
	o.mu.Lock()
	done := o.sessionDone
	o.mu.Unlock()
	if stillWaitingAtLimit {
		// Drive both deadlines directly while the real peer keeps reporting
		// a pending prompt. Stop the timers whose callbacks we replace.
		stopDeadline := func() {
			t.Helper()
			o.mu.Lock()
			defer o.mu.Unlock()
			if o.sessionDone != done || o.sessionOutcome == nil || o.sessionOutcome.switchTimer == nil || !o.sessionOutcome.switchTimer.Stop() {
				t.Fatal("expected a live deadline for the original switch")
			}
		}
		stopDeadline()
		o.checkInputSwitchDeadline(done, peerID, time.Now().Add(inputSwitchPermissionLimit))
		if !check(localapi.SwitchWaitingPeerPermission, "") {
			t.Fatal("acquisition deadline interrupted the pending peer prompt")
		}
		stopDeadline()
		o.checkInputSwitchDeadline(done, peerID, time.Now())
		waitDeviceFile(t, ctx, "local outcome at peer approval limit", func() bool {
			return check(localapi.SwitchLocal, localapi.SwitchRemotePermissionExpired)
		})
		status, err := baseClient.WorkspaceStatusV6(ctx)
		if err != nil || status.State != "LOCAL" || status.StopReason != localapi.StopReasonInputSwitchTimeout {
			t.Fatal("unexpected outcome at approval limit", status.State, status.StopReason, err)
		}
		return
	}
	close(allowExpiry)
	waitDeviceFile(t, ctx, "authenticated peer permission expired", func() bool {
		return check(localapi.SwitchPeerPermissionExpired, localapi.SwitchRemotePermissionExpired)
	})
	o.checkInputSwitchDeadline(done, peerID, time.Now())
	waitDeviceFile(t, ctx, "local outcome after peer permission expiry", func() bool {
		return check(localapi.SwitchLocal, localapi.SwitchRemotePermissionExpired)
	})

	start()
	if !check(localapi.SwitchConnecting, "") ||
		o.updates.InspectWorkspace(peerID, time.Now()).State != peerupdate.InputPermissionExpired {
		t.Fatal("an old peer expiry leaked into the next attempt or the test missed the old observation")
	}
	if _, err := baseClient.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if !check(localapi.SwitchLocal, localapi.SwitchCancelled) {
		t.Fatal("explicit cancellation did not retire the pending switch")
	}
}
