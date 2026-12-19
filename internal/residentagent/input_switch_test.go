//go:build linux || windows

package residentagent

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/truststore"
	"github.com/0disoft/krasis/internal/wininput"
)

func TestInputSwitchReleasesOldSessionAndKeepsItsFileTransfer(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	local, room, living := newFlowNode(t, ctx), newFlowNode(t, ctx), newFlowNode(t, ctx)
	for _, node := range []flowNode{local, room, living} {
		manager, err := peerupdate.Open(filepath.Dir(node.control), localapi.AgentGeneration)
		if err != nil {
			t.Fatal(err)
		}
		node.operations.updates = manager
		defer manager.Close()
	}

	ports := newDeviceFilePorts(local)
	ports.link(t, local, room, "local", "room", ports.reserve(t).Addr().String())
	ports.link(t, local, living, "local", "living", ports.reserve(t).Addr().String())
	roomID := deviceFileTestPeer(t, local, "room")
	livingID := deviceFileTestPeer(t, local, "living")
	localID := deviceFileTestPeer(t, room, "local")
	if _, err := local.pairing.trust.SetConnectionEdge("living", livingID, "LEFT"); err != nil {
		t.Fatal(err)
	}
	ports.start(t, ctx)
	local.operations.localAppData = t.TempDir()
	local.operations.switchPreflight = func(alias, fingerprint string) error {
		_, err := prepareProductConnectionMode(local.pairing.identities, local.pairing.trust, alias, true, fingerprint)
		return err
	}
	allowCleanup, cleaning := make(chan struct{}), make(chan struct{})
	type prepared struct{ fingerprint, edge string }
	started := make(chan prepared, 2)
	local.operations.runner = func(ctx context.Context, alias string, observer agent.SupervisorObserver) error {
		connection, err := prepareProductConnectionMode(local.pairing.identities, local.pairing.trust, alias, true, localapi.PeerFingerprint(ctx))
		if err != nil {
			return err
		}
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
		started <- prepared{connection.profile.Fingerprint, string(connection.edge)}
		<-ctx.Done()
		if alias == "room" {
			close(cleaning)
			select {
			case <-allowCleanup:
			case <-t.Context().Done():
			}
		}
		return context.Cause(ctx)
	}
	readStarted := func() prepared {
		t.Helper()
		select {
		case p := <-started:
			return p
		case <-ctx.Done():
			t.Fatal("input runner did not start", ctx.Err())
			return prepared{}
		}
	}
	unblocked := false
	defer func() {
		if !unblocked {
			close(allowCleanup)
		}
	}()

	sender := deviceFileTestClient(t, local)
	receiver := deviceFileTestClient(t, room)
	if result, err := sender.Connect(localapi.WithPeerFingerprint(ctx, roomID), "room"); err != nil || result.Code != "connect_started" {
		t.Fatal(result, err)
	}
	if got := readStarted(); got.fingerprint != roomID {
		t.Fatal(got)
	}

	waitDeviceFile(t, ctx, "room file capability", func() bool {
		return local.operations.updates.InspectWorkspace(roomID, time.Now()).Capabilities.DeviceFiles
	})
	content := bytes.Repeat([]byte("room file\n"), 1024)
	source := filepath.Join(t.TempDir(), "room.txt")
	if err := os.WriteFile(source, content, 0600); err != nil {
		t.Fatal(err)
	}
	out := deviceFileRequest(t, ctx, sender, localapi.DeviceFilesRequest{Action: "SEND", Peer: roomID, Path: source})
	if out.Code != "ok" || out.Transfers.Outgoing == nil {
		t.Fatal(out)
	}
	id := out.Transfers.Outgoing.ID
	waitDeviceFile(t, ctx, "room file offer", func() bool {
		for _, item := range deviceFileRequest(t, ctx, receiver, localapi.DeviceFilesRequest{Action: "STATUS"}).Transfers.Incoming {
			if item.ID == id && item.State == "WAITING" {
				return true
			}
		}
		return false
	})

	if result, err := sender.SwitchInput(ctx, "living"); err == nil {
		t.Fatal("switch without a selected identity accepted", result)
	}
	target := localapi.WithPeerFingerprint(ctx, livingID)
	switchResult := make(chan localapi.OperationResult, 1)
	go func() {
		result, _ := sender.SwitchInput(target, "living")
		switchResult <- result
	}()
	select {
	case <-cleaning:
	case <-ctx.Done():
		t.Fatal("old runner did not start cleanup", ctx.Err())
	}
	if got, err := sender.SwitchInput(target, "living"); err != nil || got.Code != "input_switch_busy" {
		t.Fatal("second switch was admitted", got, err)
	}
	if status, err := sender.WorkspaceStatusV6(ctx); err != nil || status.InputSwitch == nil ||
		*status.InputSwitch != (localapi.InputSwitchStatus{Target: livingID, Phase: localapi.SwitchReleasing}) || status.PeerAlias != "room" {
		t.Fatal("release must identify the new target while the old runner still owns input", status, err)
	}
	if status, err := sender.WorkspaceStatusV5(ctx); err != nil || status.InputSwitch != nil {
		t.Fatal("legacy projection changed", status, err)
	}
	if got, err := local.operations.ReleaseClaim(ctx, "during-switch", 609, "", true); err != nil || got.Code != "agent_busy" {
		t.Fatal("an update was admitted during input release", got, err)
	}
	if got, err := sender.Connect(target, "living"); err != nil || got.Code != "input_switch_busy" {
		t.Fatal("ordinary connect bypassed switch reservation", got, err)
	}
	select {
	case got := <-started:
		t.Fatal("new runner before cleanup", got)
	default:
	}
	folder := t.TempDir()
	if got := deviceFileRequest(t, ctx, receiver, localapi.DeviceFilesRequest{Action: "ACCEPT", Peer: localID, ID: id, Path: folder}); got.Code != "ok" {
		t.Fatal(got)
	}
	// The target's saved placement is read again after the old runner exits.
	// The authenticated workers briefly hold a shared lock. Only retry a
	// rejected lock acquisition, never a completed write or a switch.
	deadline := time.Now().Add(time.Second)
	for {
		_, err := local.pairing.trust.SetConnectionEdge("living", livingID, "RIGHT")
		if err == nil {
			break
		}
		if !errors.Is(err, truststore.ErrStoreBusy) || time.Now().After(deadline) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	close(allowCleanup)
	unblocked = true
	select {
	case got := <-switchResult:
		if got.Code != "connect_started" {
			t.Fatal(got)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if got := readStarted(); got != (prepared{livingID, "RIGHT"}) {
		t.Fatal("wrong target or stale saved placement", got)
	}
	if status, err := sender.Status(ctx); err != nil || status.State != "CONNECTED" || status.PeerAlias != "living" {
		t.Fatal(status, err)
	}
	if status, err := sender.WorkspaceStatusV6(ctx); err != nil || status.InputSwitch == nil ||
		*status.InputSwitch != (localapi.InputSwitchStatus{Target: livingID, Phase: localapi.SwitchConnected}) {
		t.Fatal("did not project the proven connection", status, err)
	}
	if resume, err := appsettings.LoadResume(local.operations.localAppData); err != nil || resume.ManualStop ||
		resume.Alias != "living" || resume.Fingerprint != livingID {
		t.Fatal("connected destination not saved for recovery", resume, err)
	}
	waitDeviceFile(t, ctx, "file receipt from the original peer", func() bool {
		got := deviceFileRequest(t, ctx, sender, localapi.DeviceFilesRequest{Action: "STATUS"}).Transfers.Outgoing
		return got != nil && got.ID == id && got.State == "COMPLETED"
	})
	if data, err := os.ReadFile(filepath.Join(folder, "Krasis Received", "room.txt")); err != nil || !bytes.Equal(data, content) {
		t.Fatal("room file did not arrive unchanged", err)
	}
}

func TestInputSwitchRejectsLateOrUnsafeReplacement(t *testing.T) {
	for _, test := range []struct {
		name, code string
		phase      localapi.InputSwitchPhase
		reason     localapi.InputSwitchReason
		cleanupErr error
	}{
		{"trust revoked during release", "selected_peer_changed", localapi.SwitchLocal, localapi.SwitchTargetChanged, nil},
		{"manual stop during release", "operation_cancelled", localapi.SwitchLocal, localapi.SwitchCancelled, nil},
		{"cleanup failed", "session_failed", localapi.SwitchRecoveryRequired, localapi.SwitchReleaseFailed, errors.New("input release failed")},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				store, old, next := switchTrust()
				operations := testOperations(t, func(ctx context.Context, alias string, _ agent.SupervisorObserver) error {
					if alias != old.PeerAlias {
						t.Error("unsafe replacement started", alias)
						return nil
					}
					<-ctx.Done()
					<-release
					return errors.Join(context.Cause(ctx), test.cleanupErr)
				})
				operations.trust = store
				operations.Connect(t.Context(), old)
				result := make(chan localapi.OperationResult, 1)
				go func() { got, _ := operations.SwitchInput(t.Context(), next); result <- got }()
				synctest.Wait()
				var stopDone chan struct{}
				switch test.name {
				case "trust revoked during release":
					now := time.Now()
					store.document.Peers[1].RevokedAt = &now
				case "manual stop during release":
					stopDone = make(chan struct{})
					go func() { _, _ = operations.Disconnect(t.Context(), localapi.OperationRequest{}); close(stopDone) }()
					synctest.Wait()
				}
				close(release)
				if got := <-result; got.Code != test.code {
					t.Fatal(got)
				}
				if stopDone != nil {
					<-stopDone
				}
				want := "LOCAL"
				if test.cleanupErr != nil {
					want = "FAULTED"
				}
				if status, _ := operations.WorkspaceStatusV6(t.Context()); status.State != want || status.InputSwitch == nil ||
					*status.InputSwitch != (localapi.InputSwitchStatus{Target: next.Fingerprint, Phase: test.phase, Reason: test.reason}) {
					t.Fatal(status.State, status.InputSwitch)
				}
			})
		})
	}
}

func TestInputSwitchAcquisitionTimeoutLeavesLocalAndDoesNotRememberUnreachablePeer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, old, next := switchTrust()
		beginAcquisition := make(chan struct{})
		operations := testOperations(t, func(ctx context.Context, alias string, observer agent.SupervisorObserver) error {
			if alias == next.PeerAlias {
				observer.(*sessionObserver).ObserveInputPermission(next.Fingerprint, true)
				<-beginAcquisition
				observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorAcquiring})
			}
			<-ctx.Done()
			return context.Cause(ctx)
		})
		operations.trust = store
		operations.localAppData = t.TempDir()
		if got, _ := operations.Connect(t.Context(), old); got.Code != "connect_started" {
			t.Fatal(got)
		}
		if got, _ := operations.SwitchInput(t.Context(), next); got.Code != "connect_started" {
			t.Fatal(got)
		}
		time.Sleep(inputSwitchAcquireTimeout + time.Second)
		if status, _ := operations.WorkspaceStatusV6(t.Context()); status.State != "CONNECTING" ||
			status.WorkspaceInput.State != peerupdate.InputWaitingPermission || status.InputSwitch == nil ||
			*status.InputSwitch != (localapi.InputSwitchStatus{Target: next.Fingerprint, Phase: localapi.SwitchWaitingLocalPermission}) {
			t.Fatal("local permission time was consumed by the network timeout", status)
		}
		if got, err := operations.ReleaseClaim(t.Context(), "during-permission", 609, "", true); err != nil || got.Code != "agent_busy" {
			t.Fatal("an update was admitted during permission wait", got, err)
		}
		close(beginAcquisition)
		synctest.Wait()
		time.Sleep(inputSwitchAcquireTimeout + time.Second)
		synctest.Wait()
		if status, _ := operations.WorkspaceStatusV6(t.Context()); status.State != "LOCAL" || status.StopReason != localapi.StopReasonInputSwitchTimeout ||
			status.InputSwitch == nil || *status.InputSwitch != (localapi.InputSwitchStatus{Target: next.Fingerprint, Phase: localapi.SwitchLocal, Reason: localapi.SwitchConnectionTimeout}) {
			t.Fatal(status.State, status.StopReason, status.InputSwitch)
		}
		if resume, err := appsettings.LoadResume(operations.localAppData); err != nil || !resume.ManualStop || resume.Alias != "" {
			t.Fatal("unreachable peer or previous peer saved for recovery", resume, err)
		}
		if result, _ := operations.Connect(t.Context(), localapi.OperationRequest{PeerAlias: old.PeerAlias, Fingerprint: old.Fingerprint, AutomaticResume: true}); result.Code != "resume_cancelled" {
			t.Fatal("unexpected automatic resume", result)
		}
	})
}

func switchTrust() (*stubTrustStore, localapi.OperationRequest, localapi.OperationRequest) {
	old := localapi.OperationRequest{PeerAlias: "room", Fingerprint: strings.Repeat("a", 64)}
	next := localapi.OperationRequest{PeerAlias: "living", Fingerprint: strings.Repeat("b", 64)}
	store := &stubTrustStore{document: truststore.Document{Peers: []truststore.PeerRecord{
		{Alias: old.PeerAlias, Fingerprint: old.Fingerprint},
		{Alias: next.PeerAlias, Fingerprint: next.Fingerprint},
	}}}
	return store, old, next
}

func TestInputSwitchIgnoresRetiredObserverAndRetainsLocalPermissionExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, old, next := switchTrust()
		expire := make(chan struct{})
		runners := make(chan *sessionObserver, 2)
		o := testOperations(t, func(ctx context.Context, alias string, observer agent.SupervisorObserver) error {
			runner := observer.(*sessionObserver)
			runners <- runner
			if alias == next.PeerAlias {
				runner.ObserveInputPermission(next.Fingerprint, true)
				<-expire
				runner.ObserveInputPermission(next.Fingerprint, false)
				return wininput.ErrWaylandPermissionExpired
			}
			<-ctx.Done()
			return context.Cause(ctx)
		})
		o.trust = store
		if got, _ := o.Connect(t.Context(), old); got.Code != "connect_started" {
			t.Fatal(got)
		}
		retired := <-runners
		if got, _ := o.SwitchInput(t.Context(), next); got.Code != "connect_started" {
			t.Fatal(got)
		}
		<-runners
		synctest.Wait()
		retired.ObserveInputPermission(next.Fingerprint, false)
		retired.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
		if status, _ := o.WorkspaceStatusV6(t.Context()); status.InputSwitch == nil ||
			status.InputSwitch.Phase != localapi.SwitchWaitingLocalPermission || status.State != "CONNECTING" {
			t.Fatal(status.State, status.InputSwitch)
		}
		close(expire)
		synctest.Wait()
		if status, _ := o.WorkspaceStatusV6(t.Context()); status.InputSwitch == nil ||
			*status.InputSwitch != (localapi.InputSwitchStatus{Target: next.Fingerprint, Phase: localapi.SwitchLocal, Reason: localapi.SwitchLocalPermissionExpired}) ||
			status.State != "LOCAL" || status.StopReason != localapi.StopReasonInputPermissionExpired || status.PeerAlias != next.PeerAlias {
			t.Fatal(status.State, status.StopReason, status.InputSwitch)
		}
	})
}

func TestInputSwitchReconnectOutlivesInitialAcquisitionDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, _, next := switchTrust()
		started := make(chan agent.SupervisorObserver, 1)
		o := testOperations(t, func(ctx context.Context, _ string, observer agent.SupervisorObserver) error {
			observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorAcquiring})
			started <- observer
			<-ctx.Done()
			return context.Cause(ctx)
		})
		o.trust = store
		o.localAppData = t.TempDir()
		if got, err := o.SwitchInput(t.Context(), next); err != nil || got.Code != "connect_started" {
			t.Fatal(got, err)
		}
		defer o.Disconnect(t.Context(), localapi.OperationRequest{})
		observer := <-started
		check := func(state string, phase localapi.InputSwitchPhase) {
			t.Helper()
			synctest.Wait()
			status, err := o.WorkspaceStatusV6(t.Context())
			if err != nil || status.State != state || status.PeerAlias != next.PeerAlias {
				t.Fatalf("want %s for %s, got %s for %s: %v", state, next.PeerAlias, status.State, status.PeerAlias, err)
			}
			if phase == "" {
				if status.InputSwitch != nil {
					t.Fatalf("stale switch after backoff: %+v", status.InputSwitch)
				}
			} else if status.InputSwitch == nil || *status.InputSwitch != (localapi.InputSwitchStatus{Target: next.Fingerprint, Phase: phase}) {
				t.Fatalf("want %s, got %+v", phase, status.InputSwitch)
			}
		}
		time.Sleep(30*time.Second - time.Millisecond)
		check("CONNECTING", localapi.SwitchConnecting)
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
		check("CONNECTED", localapi.SwitchConnected)
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorBackoff})
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorAcquiring})
		check("RECONNECTING", "")
		time.Sleep(31 * time.Second)
		check("RECONNECTING", "")
		if resume, err := appsettings.LoadResume(o.localAppData); err != nil || resume.ManualStop || resume.Alias != next.PeerAlias || resume.Fingerprint != next.Fingerprint {
			t.Fatal("lost the connected destination during retry", resume, err)
		}
		observer.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
		check("CONNECTED", "")
	})
}
