package productpanel

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
)

type resumeTestClient struct {
	*fakeClient
	info       localapi.RuntimeInfo
	rejects    int
	uncertain  bool
	manualStop bool
}

type stagedResumeClient struct {
	*resumeTestClient
	statusCalls, trustCalls int
	failStatus, failTrust   int
}

type acceptedLocalResumeClient struct{ *resumeTestClient }

func (c *acceptedLocalResumeClient) ResumeConnection(context.Context, string) (localapi.OperationResult, error) {
	c.connects++
	return localapi.OperationResult{Status: "COMPLETED", Code: "connect_started"}, nil
}

func TestUpdateResumeDoesNotReplayAcceptedConnectionAfterLocalObservation(t *testing.T) {
	b, base, now := newResumeTest(t, nil)
	c := &acceptedLocalResumeClient{base}
	b.open = func() (Client, error) { return c, nil }
	b.tick(now)
	if base.connects != 1 || b.updatedResume == nil || !b.updatedResume.accepted {
		t.Fatal("accepted request was not retained", base.connects, b.Refresh())
	}
	for _, delay := range []time.Duration{6 * time.Second, 12 * time.Second, 91 * time.Second, 100 * time.Second} {
		b.tick(now.Add(delay))
	}
	if base.connects != 1 || !b.recovery.uncertain || b.Refresh().Code != "outcome_unknown" {
		t.Fatal("accepted request was replayed or uncertainty was lost", base.connects, b.Refresh())
	}
}

func (c *stagedResumeClient) Status(ctx context.Context) (localapi.Status, error) {
	c.statusCalls++
	if c.statusCalls == c.failStatus {
		return localapi.Status{}, errors.New("status unreadable")
	}
	return c.resumeTestClient.Status(ctx)
}

func (c *stagedResumeClient) Trust(ctx context.Context) (localapi.Trust, error) {
	c.trustCalls++
	if c.trustCalls == c.failTrust {
		return localapi.Trust{}, errors.New("trust unreadable")
	}
	return c.resumeTestClient.Trust(ctx)
}

func TestUpdateResumeRetriesOnlyFailuresBeforeSending(t *testing.T) {
	for _, phase := range []string{"status_before_send", "trust_before_send", "status_after_send"} {
		t.Run(phase, func(t *testing.T) {
			b, base, now := newResumeTest(t, nil)
			c := &stagedResumeClient{resumeTestClient: base}
			b.open = func() (Client, error) { return c, nil }
			switch phase {
			case "status_before_send":
				c.failStatus = 3 // Tick, fresh observation, then Resume preflight.
			case "trust_before_send":
				c.failTrust = 4 // Last identity check immediately before dispatch.
			case "status_after_send":
				c.failStatus = 4 // Successful command, then lost confirmation.
			}
			b.tick(now)
			if phase == "status_after_send" {
				if base.connects != 1 || b.Refresh().Code != "outcome_unknown" || !b.updatedResume.uncertain {
					t.Fatal("post-send loss became retryable", b.Refresh(), base.connects)
				}
				base.state = "LOCAL" // A later idle observation does not prove rejection.
			} else if base.connects != 0 || b.Refresh().Code != "unavailable" || b.updatedResume.uncertain {
				t.Fatal("pre-send failure consumed the request", b.Refresh(), base.connects)
			}
			b.tick(now.Add(6 * time.Second))
			b.tick(now.Add(12 * time.Second))
			if base.connects != 1 {
				t.Fatal("lost request or duplicate mutation", phase, base.connects)
			}
		})
	}
}

func (c *resumeTestClient) Runtime(context.Context) (localapi.RuntimeInfo, error) { return c.info, nil }
func (c *resumeTestClient) Status(ctx context.Context) (localapi.Status, error) {
	v, err := c.fakeClient.Status(ctx)
	if v.State == "CONNECTED" || v.State == "CONNECTING" || v.State == "RECONNECTING" {
		v.PeerAlias = "B"
	}
	return v, err
}
func (c *resumeTestClient) Connect(ctx context.Context, alias string) (localapi.OperationResult, error) {
	if c.uncertain {
		c.connects++
		return localapi.OperationResult{}, errors.New("lost response")
	}
	if c.rejects > 0 {
		c.rejects--
		c.connects++
		return localapi.OperationResult{Status: "REJECTED"}, nil
	}
	return c.fakeClient.Connect(ctx, alias)
}
func (c *resumeTestClient) ResumeConnection(ctx context.Context, alias string) (localapi.OperationResult, error) {
	if c.manualStop {
		return localapi.OperationResult{Status: "REJECTED", Code: "resume_cancelled"}, nil
	}
	return c.Connect(ctx, alias)
}

func newResumeTest(t *testing.T, ensure func(context.Context) error) (*DesktopLifecycle, *resumeTestClient, time.Time) {
	t.Helper()
	revision, fp := strings.Repeat("a", 40), strings.Repeat("b", 64)
	c := &resumeTestClient{fakeClient: &fakeClient{state: "LOCAL", peers: []localapi.TrustedPeer{{Alias: "B", Fingerprint: fp}}}, info: localapi.RuntimeInfo{Protocol: localapi.AgentProtocol, Generation: localapi.AgentGeneration, Build: revision}}
	if ensure == nil {
		ensure = func(context.Context) error { return nil }
	}
	b := NewDesktopLifecycle(context.Background(), func() (Client, error) { return c, nil }, ensure, nil)
	if err := b.SetUpdatedWorkspaceResume(WorkspaceUpdateLaunch{Alias: "B", Fingerprint: fp, Revision: revision}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	b.startUpdatedResumeWindow(now)
	return b, c, now
}

func TestUpdateResumeSurvivesBusyStartupAndHandsOffAcceptedConnection(t *testing.T) {
	starts := 0
	b, c, now := newResumeTest(t, func(context.Context) error {
		starts++
		if starts == 1 {
			return ErrStartupBusy
		}
		return nil
	})
	wakes := 0
	b.UpdateResumeStarted = func(_ context.Context, value BridgeSnapshot, fingerprint string) {
		if value.State != "CONNECTING" || fingerprint != c.peers[0].Fingerprint {
			t.Fatal("unexpected resume target", value, fingerprint)
		}
		wakes++
	}
	b.tick(now)
	if b.Refresh().Code != "startup_busy" || b.updatedResume == nil || c.connects != 0 {
		t.Fatal(b.Refresh(), c.connects)
	}
	b.tick(now.Add(time.Second))
	if starts != 1 {
		t.Fatal("busy startup retried without backoff")
	}
	b.tick(now.Add(6 * time.Second))
	if c.connects != 1 || b.Refresh().State != "CONNECTING" || b.updatedResume == nil {
		t.Fatal(b.Refresh(), c.connects)
	}
	b.tick(now.Add(12 * time.Second))
	if c.connects != 1 || starts != 2 || wakes != 1 {
		t.Fatal("accepted connect/startup replayed")
	}
	c.state = "CONNECTED"
	b.tick(now.Add(15 * time.Second))
	if b.updatedResume != nil || b.recovery.Alias != "B" || b.recovery.Fingerprint != c.peers[0].Fingerprint {
		t.Fatal("connected request not handed to ordinary recovery")
	}
}

func TestUpdateResumeRetriesKnownRejectionButBoundsAttemptsAndTime(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	c.rejects = 10
	for i := 0; i < 5; i++ {
		b.tick(now.Add(time.Duration(i) * 6 * time.Second))
	}
	if c.connects != 3 || b.updatedResume != nil || b.Refresh().Code != "recovery_exhausted" {
		t.Fatal(c.connects, b.Refresh())
	}
	b, c, now = newResumeTest(t, nil)
	b.tick(now.Add(91 * time.Second))
	if c.connects != 0 || b.updatedResume != nil || b.Refresh().Code != "recovery_exhausted" {
		t.Fatal("expired request executed")
	}
}

func TestUpdateResumeNeverReplaysAnUncertainConnect(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	c.uncertain = true
	b.tick(now)
	for i := 1; i < 5; i++ {
		b.tick(now.Add(time.Duration(i) * 6 * time.Second))
	}
	if c.connects != 1 || b.Refresh().Code != "outcome_unknown" {
		t.Fatal(c.connects, b.Refresh())
	}
	c.state = "CONNECTED"
	b.tick(now.Add(30 * time.Second))
	if b.updatedResume != nil || c.connects != 1 {
		t.Fatal("read-only confirmation failed")
	}
}

func TestUpdateResumeRejectsChangedTrustBuildAndPermanentStartupFailure(t *testing.T) {
	for _, mode := range []string{"fingerprint", "revoked", "duplicate", "build", "generation", "protocol", "permanent"} {
		t.Run(mode, func(t *testing.T) {
			b, c, now := newResumeTest(t, nil)
			switch mode {
			case "fingerprint":
				c.peers[0].Fingerprint = strings.Repeat("c", 64)
			case "revoked":
				c.peers[0].Revoked = true
			case "duplicate":
				c.peers = append(c.peers, c.peers[0])
			case "build":
				c.info.Build = strings.Repeat("c", 40)
			case "generation":
				c.info.Generation--
			case "protocol":
				c.info.Protocol++
			case "permanent":
				b.ensure = func(context.Context) error { return ErrAgentRecoveryFailed }
			}
			b.tick(now)
			b.tick(now.Add(6 * time.Second))
			if c.connects != 0 || b.updatedResume != nil {
				t.Fatal(mode, c.connects, b.Refresh())
			}
		})
	}
}

func TestUpdateResumeStopsOnUserDisconnectAndDuringInflightStartup(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	b.Disconnect()
	b.tick(now)
	if c.connects != 0 || b.updatedResume != nil {
		t.Fatal("manual disconnect ignored")
	}
	entered := make(chan struct{})
	b, c, now = newResumeTest(t, func(ctx context.Context) error { close(entered); <-ctx.Done(); return ctx.Err() })
	done := make(chan struct{})
	go func() { b.tick(now); close(done) }()
	<-entered
	b.Disconnect()
	<-done
	b.tick(now.Add(6 * time.Second))
	if c.connects != 0 || b.updatedResume != nil {
		t.Fatal("canceled startup reconnected")
	}
}

func TestUpdateResumeDoesNotCreateSessionForPublicRelease(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	b.updatedResume = nil
	if err := b.SetUpdatedWorkspaceResume(WorkspaceUpdateLaunch{Revision: c.info.Build}); err != nil {
		t.Fatal(err)
	}
	b.tick(now)
	if c.connects != 0 || b.updatedResume != nil {
		t.Fatal("public release invented peer")
	}
}

func TestUpdateResumeRemainsPendingAfterInitialStartupBusy(t *testing.T) {
	starts := 0
	b, c, now := newResumeTest(t, func(context.Context) error {
		starts++
		if starts == 1 {
			return ErrStartupBusy
		}
		return nil
	})
	b.initialize(context.Background(), NewDesktopBridge(context.Background(), b.open).Refresh())
	if b.updatedResume == nil || b.Refresh().Code != "startup_busy" {
		t.Fatal("initial startup lost the launch identity")
	}
	b.tick(now)
	if c.connects != 1 || starts != 2 {
		t.Fatal("pending update did not resume after startup recovered", c.connects, starts)
	}
}

func TestUpdateResumeRechecksTrustAfterStartupAndStopsWithOwner(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	b.ensure = func(context.Context) error { c.peers[0].Fingerprint = strings.Repeat("c", 64); return nil }
	b.tick(now)
	if c.connects != 0 || b.updatedResume != nil {
		t.Fatal("trust changed during startup but CONNECT was sent")
	}
	b, c, now = newResumeTest(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	b.ctx = ctx
	cancel()
	b.tick(now)
	if c.connects != 0 || b.updatedResume != nil {
		t.Fatal("shutdown replayed update resume")
	}
}

func TestUpdateResumePreservesLegacyPinnedIdentityAndTransientTrustFailures(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	c.trustErr = errors.New("temporarily unreadable")
	b.tick(now)
	if b.updatedResume == nil || c.connects != 0 {
		t.Fatal("temporary trust read lost resume")
	}
	c.trustErr = nil
	b.tick(now.Add(6 * time.Second))
	if c.connects != 1 {
		t.Fatal("trust read recovery did not resume")
	}
	b, c, now = newResumeTest(t, nil)
	b.updatedResume.launch.Fingerprint = ""
	c.rejects = 1
	b.tick(now)
	c.peers[0].Fingerprint = strings.Repeat("c", 64)
	b.tick(now.Add(6 * time.Second))
	if c.connects != 1 || b.updatedResume != nil {
		t.Fatal("legacy peer was rebound during retry")
	}
}

func TestUpdateResumeWaitsThroughTrustFailureDuringAcceptedConnection(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	b.tick(now)
	if c.connects != 1 || c.state != "CONNECTING" {
		t.Fatal("setup did not accept CONNECT")
	}
	c.trustErr = errors.New("temporarily unavailable")
	for _, state := range []string{"CONNECTING", "RECONNECTING", "CONNECTED"} {
		c.state = state
		b.tick(now.Add(6 * time.Second))
		if b.updatedResume == nil || c.connects != 1 || b.Refresh().PeerAlias != "B" || b.Refresh().Code != "unavailable" {
			t.Fatal("trust read failure became a peer change", state, b.Refresh())
		}
	}
	c.trustErr = nil
	b.tick(now.Add(12 * time.Second))
	if b.updatedResume != nil || b.recovery.Alias != "B" || c.connects != 1 {
		t.Fatal("confirmation did not complete recovery")
	}
}

func TestUpdateResumeHonorsCLIStopAndStopBetweenReadAndConnect(t *testing.T) {
	for _, racing := range []bool{false, true} {
		b, c, now := newResumeTest(t, nil)
		if racing {
			b.ensure = func(context.Context) error { c.manualStop = true; return nil }
		} else {
			b.tick(now)
			c.state = "LOCAL"
			c.manualStop = true // CLI bypasses DesktopLifecycle.Disconnect.
		}
		before := c.connects
		b.tick(now.Add(6 * time.Second))
		b.tick(now.Add(12 * time.Second))
		if !racing {
			// A CLI stop after an accepted request is not observable from LOCAL
			// alone. Do not send another request merely to probe the stop latch.
			b.tick(now.Add(91 * time.Second))
			if c.connects != before || b.updatedResume != nil || !b.recovery.uncertain {
				t.Fatal("accepted request was replayed after CLI stop", c.connects, b.Refresh())
			}
			continue
		}
		if c.connects != before || b.updatedResume != nil || !b.recovery.blocked {
			t.Fatal("manual stop was overwritten", racing, c.connects, b.Refresh())
		}
	}
}

func TestUpdateResumeWindowStartsOnlyAfterPreparationAndNeverRenews(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	launch := b.updatedResume.launch
	if err := b.SetUpdatedWorkspaceResume(launch); err != nil {
		t.Fatal(err)
	}
	if !b.updatedResume.deadline.IsZero() {
		t.Fatal("configuration consumed reconnect budget")
	}
	b.tick(now.Add(2 * time.Minute))
	if c.connects != 0 || b.updatedResume == nil {
		t.Fatal("reconnect ran before initialization finished")
	}
	ready := now.Add(2 * time.Minute)
	b.startUpdatedResumeWindow(ready)
	deadline := b.updatedResume.deadline
	b.tick(ready)
	if c.connects != 1 || deadline != ready.Add(90*time.Second) {
		t.Fatal("late preparation lost reconnect budget")
	}
	b.startUpdatedResumeWindow(ready.Add(time.Minute))
	if b.updatedResume.deadline != deadline {
		t.Fatal("reconnect window renewed")
	}
	b.tick(deadline.Add(time.Second))
	if b.updatedResume != nil || b.Refresh().Code != "ok" || b.Refresh().State != "CONNECTING" || c.connects != 1 {
		t.Fatal("reconnect budget no longer expires")
	}
}

func TestLifecycleResumesUpdateAfterLongInitialPreparation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		starts := 0
		b, c, _ := newResumeTest(t, func(context.Context) error {
			starts++
			if starts == 1 {
				time.Sleep(2 * time.Minute)
			}
			return nil
		})
		if err := b.SetUpdatedWorkspaceResume(b.updatedResume.launch); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		b.ctx = ctx
		done := make(chan struct{})
		go func() { defer close(done); b.Run() }()
		time.Sleep(2*time.Minute + 2*time.Second)
		cancel()
		<-done
		if c.connects != 1 || b.Refresh().State != "CONNECTING" {
			t.Fatal("initial preparation exhausted resume", c.connects, b.Refresh())
		}
	})
}

func TestUpdatedLaunchResumesBeforeSlowDesktopRegistration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		starts, registrations := 0, 0
		b, c, _ := newResumeTest(t, func(context.Context) error {
			starts++
			return nil
		})
		if err := b.SetUpdatedWorkspaceResume(b.updatedResume.launch); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		b.ctx = ctx
		b.StartupReady = func() {
			registrations++
			time.Sleep(20 * time.Second)
		}
		done := make(chan struct{})
		go func() { defer close(done); b.Run() }()
		synctest.Wait()
		if c.connects != 1 || registrations != 1 || b.Refresh().State != "CONNECTING" {
			t.Errorf("registration blocked resume: connects=%d registrations=%d state=%s", c.connects, registrations, b.Refresh().State)
		}
		time.Sleep(25 * time.Second)
		cancel()
		<-done
		if starts != 1 || registrations != 1 || c.connects != 1 {
			t.Fatalf("duplicate work: starts=%d registrations=%d connects=%d", starts, registrations, c.connects)
		}
	})
}

func TestFreshUpdateResumeChecksPeerAndBuildBeforeDispatch(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*resumeTestClient)
		code   string
	}{
		{"peer changed", func(c *resumeTestClient) { c.peers[0].Fingerprint = strings.Repeat("c", 64) }, "stale_peer"},
		{"different build", func(c *resumeTestClient) { c.info.Build = strings.Repeat("d", 40) }, "agent_incompatible"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, c, _ := newResumeTest(t, nil)
			if err := b.SetUpdatedWorkspaceResume(b.updatedResume.launch); err != nil {
				t.Fatal(err)
			}
			tc.change(c)
			ctx := context.Background()
			value := b.initialize(ctx, NewDesktopBridge(ctx, b.open).Refresh())
			if value.Code != tc.code || c.connects != 0 || b.updatedResume != nil {
				t.Fatal(value.Code, c.connects, b.updatedResume)
			}
		})
	}
}

func TestPreparedUpdateResumesBeforeUIAndNeverReplays(t *testing.T) {
	for _, mode := range []string{"accepted", "lost reply", "changed peer", "changed build", "manual stop", "unpinned", "already connected"} {
		t.Run(mode, func(t *testing.T) {
			starts := 0
			b, c, _ := newResumeTest(t, func(context.Context) error { starts++; return nil })
			launch := b.updatedResume.launch
			want := 0
			switch mode {
			case "accepted":
				want = 1
			case "lost reply":
				c.uncertain = true
				want = 1
			case "changed peer":
				c.peers[0].Fingerprint = strings.Repeat("c", 64)
			case "changed build":
				c.info.Build = strings.Repeat("d", 40)
			case "manual stop":
				c.manualStop = true
			case "unpinned":
				launch.Fingerprint = ""
			case "already connected":
				c.state = "CONNECTED"
			}
			if err := b.SetUpdatedWorkspaceResume(launch); err != nil {
				t.Fatal(err)
			}
			b.ResumePreparedUpdate(t.Context())
			if c.connects != want || starts != 0 {
				t.Fatalf("before UI: starts=%d connects=%d", starts, c.connects)
			}
			if mode == "unpinned" || mode == "already connected" {
				if b.updatedResume == nil || !b.updatedResume.deadline.IsZero() {
					t.Fatal("unexpected early attempt")
				}
				return
			}
			if mode == "lost reply" && !b.updatedResume.uncertain {
				t.Fatal("lost reply must fence replay")
			}
			if mode == "manual stop" && !b.recovery.blocked {
				t.Fatal("manual stop ignored")
			}
			b.ResumePreparedUpdate(t.Context())
			b.initialize(t.Context(), NewDesktopBridge(t.Context(), b.open).Refresh())
			b.tick(time.Now().Add(6 * time.Second))
			if c.connects != want {
				t.Fatal("replayed or unauthorized resume", c.connects)
			}
		})
	}
}

func TestSavedUpdateWithoutPreload(t *testing.T) {
	for _, mode := range []string{"saved", "manual", "unpinned", "changed", "wrong build", "lost reply", "explicit peer"} {
		t.Run(mode, func(t *testing.T) {
			b, c, _ := newResumeTest(t, nil)
			v := b.updatedResume.launch
			saved := appsettings.Resume{Alias: v.Alias, Fingerprint: v.Fingerprint}
			b.updatedResume = nil
			v.Alias, v.Fingerprint = "", ""
			wantPin, wantCalls := true, 1
			switch mode {
			case "manual":
				saved.ManualStop = true
				wantPin, wantCalls = false, 0
			case "unpinned":
				saved.Fingerprint = ""
				wantPin, wantCalls = false, 0
			case "changed":
				c.peers[0].Fingerprint = strings.Repeat("c", 64)
				wantCalls = 0
			case "wrong build":
				c.info.Build = strings.Repeat("d", 40)
				wantCalls = 0
			case "lost reply":
				c.uncertain = true
			case "explicit peer":
				v.Alias = "other"
				wantPin, wantCalls = false, 0
			}
			if b.PinSavedUpdate(v, saved) != wantPin {
				t.Fatal("unexpected pin decision")
			}
			b.ResumePreparedUpdate(t.Context())
			if c.connects != wantCalls {
				t.Fatal("early requests", c.connects)
			}
			b.initialize(t.Context(), NewDesktopBridge(t.Context(), b.open).Refresh())
			b.tick(time.Now().Add(6 * time.Second))
			if c.connects != wantCalls {
				t.Fatal("unexpected replay", c.connects)
			}
		})
	}
}
