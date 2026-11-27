package productpanel

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
)

func TestWorkspaceUpdateArguments(t *testing.T) {
	rev := strings.Repeat("a", 40)
	for _, args := range [][]string{{"--updated-peer", "A", "--expected-build", rev}, {"--updated-peer", "A", "--expected-build", rev, "--wait-pid", "123"}} {
		got, err := ParseWorkspaceUpdateLaunch(args)
		if err != nil || got.Alias != "A" || got.Revision != rev {
			t.Fatal(got, err)
		}
	}
	for _, args := range [][]string{nil, {"--updated-peer", "A"}, {"--updated-peer", "", "--expected-build", rev}, {"--updated-peer", "A", "--expected-build", "private/path"}, {"--updated-peer", "A", "--expected-build", rev, "--wait-pid", "0"}, {"--updated-peer", "A", "--expected-build", rev, "--wait-pid", "-1"}} {
		if _, err := ParseWorkspaceUpdateLaunch(args); err == nil {
			t.Fatal("accepted", args)
		}
	}
}

type receiverClient struct {
	*settingsClient
	status                     localapi.UpdateStatus
	applied, failed, connected int
	mismatch, transport        bool
	busy                       bool
}

func (c *receiverClient) Update(_ context.Context, r localapi.UpdateRequest) (localapi.UpdateResult, error) {
	out := localapi.UpdateResult{Code: "ok", Status: c.status, Alias: "B", Directory: "native/staged"}
	switch r.Action {
	case "APPLY":
		c.applied++
		out.Code = "apply_ready"
		if c.busy {
			out.Code = "apply_busy"
		}
		if r.ID != c.status.ID || r.Peer != c.status.Peer {
			panic("wrong update claim")
		}
		if c.mismatch {
			out.Status.ID = strings.Repeat("e", 32)
		}
		if c.transport {
			return out, errors.New("private")
		}
	case "APPLY_FAILED":
		c.failed++
		out.Code = "apply_failed"
	}
	return out, nil
}
func (c *receiverClient) Connect(context.Context, string) (localapi.OperationResult, error) {
	c.connected++
	return localapi.OperationResult{Status: "COMPLETED"}, nil
}
func newReceiverClient() *receiverClient {
	c, peer := newSettingsTestClient()
	c.peers[0].Alias = "B"
	return &receiverClient{settingsClient: c, status: localapi.UpdateStatus{State: "READY", Peer: peer, ID: strings.Repeat("d", 32), Allowed: []string{peer}, Revision: strings.Repeat("c", 40), Generation: 35}}
}
func TestWorkspaceReceiverClaimsOnceAndReportsLaunchFailure(t *testing.T) {
	for _, mode := range []string{"ok", "failed", "mismatch", "transport", "changed", "denied", "revoked", "staged"} {
		t.Run(mode, func(t *testing.T) {
			c := newReceiverClient()
			launches := 0
			switch mode {
			case "mismatch":
				c.mismatch = true
			case "transport":
				c.transport = true
			case "changed":
				c.changed = true
			case "denied":
				c.status.Allowed = nil
			case "revoked":
				c.peers[0].Revoked = true
			case "staged":
				c.status.State = "STAGED"
			}
			b := NewWorkspaceUpdateReceiver(context.Background(), func() (UpdateSettingsClient, error) { return c, nil }, func(dir, rev, alias, fingerprint string) error {
				launches++
				if dir != "native/staged" || rev != c.status.Revision || alias != "B" || fingerprint != c.status.Peer {
					t.Fatal("launch mismatch")
				}
				if mode == "failed" {
					return errors.New("private")
				}
				return nil
			})
			if got := b.Poll(); got != (mode == "ok") {
				t.Fatal("apply result", got)
			}
			if b.Poll() {
				t.Fatal("repeated handoff")
			}
			switch mode {
			case "ok":
				if c.applied != 1 || launches != 1 || c.failed != 0 {
					t.Fatal(c, launches)
				}
			case "denied", "revoked", "staged":
				if c.applied != 0 || launches != 0 {
					t.Fatal("unauthorized apply")
				}
			default:
				wantLaunches := 0
				if mode == "failed" {
					wantLaunches = 1
				}
				if c.applied != 1 || c.failed != 1 || launches != wantLaunches {
					t.Fatalf("apply calls=%d, failure reports=%d, launches=%d (want %d)", c.applied, c.failed, launches, wantLaunches)
				}
			}
		})
	}
}

type receiverApplyTimeoutClient struct {
	*receiverClient
	update func(context.Context, localapi.UpdateRequest) (localapi.UpdateResult, error)
}

func (c *receiverApplyTimeoutClient) Update(ctx context.Context, request localapi.UpdateRequest) (localapi.UpdateResult, error) {
	return c.update(ctx, request)
}

func TestWorkspaceReceiverRollsBackExactClaimAfterApplyTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &receiverApplyTimeoutClient{receiverClient: newReceiverClient()}
		peer, id := c.status.Peer, c.status.ID
		var applyCtx context.Context
		c.update = func(ctx context.Context, request localapi.UpdateRequest) (localapi.UpdateResult, error) {
			result, err := c.receiverClient.Update(ctx, request)
			switch request.Action {
			case "APPLY":
				applyCtx = ctx
				c.status.State = "APPLYING"
				<-ctx.Done()
				return localapi.UpdateResult{}, ctx.Err()
			case "APPLY_FAILED":
				deadline, bounded := ctx.Deadline()
				if ctx.Err() != nil || !errors.Is(applyCtx.Err(), context.DeadlineExceeded) || !bounded || deadline.Sub(time.Now()) != 5*time.Second {
					t.Fatalf("cleanup did not get a fresh bounded context: %v, deadline=%v", ctx.Err(), deadline)
				}
				want := localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "APPLY_FAILED", Peer: peer, ID: id}
				if request != want || c.status.State != "APPLYING" {
					t.Fatalf("cleanup did not match the active claim: %+v", request)
				}
				c.status.State = "APPLY_FAILED"
			}
			return result, err
		}
		b := NewWorkspaceUpdateReceiver(t.Context(), func() (UpdateSettingsClient, error) { return c, nil }, func(string, string, string, string) error {
			t.Fatal("timed-out claim reached launch")
			return nil
		})
		if b.Poll() || c.status.State != "APPLY_FAILED" {
			t.Fatal("timed-out claim was not released", c.status.State)
		}
		c.status.State = "READY" // A later observation of the same ID must not replay APPLY.
		if b.Poll() || c.applied != 1 || c.failed != 1 {
			t.Fatalf("unexpected replay: apply calls=%d, failure reports=%d", c.applied, c.failed)
		}
	})
}

func TestWorkspaceReceiverRetriesOnlyExplicitBusyWithinBudget(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		recover                     bool
		attempts, launches, reports int
	}{
		{"agent becomes available", true, 2, 1, 0},
		{"agent stays busy", false, 3, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newReceiverClient()
				c.busy = true
				launches := 0
				b := NewWorkspaceUpdateReceiver(t.Context(), func() (UpdateSettingsClient, error) { return c, nil }, func(string, string, string, string) error { launches++; return nil })
				if b.Poll() || b.Poll() || c.applied != 1 {
					t.Fatal("busy claim launched or retried without backoff")
				}
				for attempt := 2; attempt <= tc.attempts; attempt++ {
					c.busy = !tc.recover
					time.Sleep(5*time.Second - time.Nanosecond)
					if b.Poll() || c.applied != attempt-1 {
						t.Fatalf("attempt %d ran before its backoff elapsed", attempt)
					}
					time.Sleep(time.Nanosecond)
					if b.Poll() != tc.recover || c.applied != attempt {
						t.Fatalf("attempt %d did not run at the backoff boundary", attempt)
					}
				}
				// Even a READY response from an available agent must not restart this job.
				c.busy = false
				time.Sleep(5 * time.Second)
				if b.Poll() || c.applied != tc.attempts || launches != tc.launches || c.failed != tc.reports {
					t.Fatalf("unexpected terminal state: apply calls=%d, launches=%d, failure reports=%d", c.applied, launches, c.failed)
				}
			})
		})
	}
}
func TestUpdatedWorkspaceReconnectRequiresExactBuildAndTrust(t *testing.T) {
	for _, mode := range []string{"ok", "build", "revoked"} {
		c := newReceiverClient()
		v := WorkspaceUpdateLaunch{Alias: "B", Revision: c.runtime.Build}
		if mode == "build" {
			v.Revision = strings.Repeat("e", 40)
		}
		if mode == "revoked" {
			c.peers[0].Revoked = true
		}
		err := ResumeUpdatedWorkspace(context.Background(), c, v)
		if (err == nil) != (mode == "ok") || (c.connected == 1) != (mode == "ok") {
			t.Fatal(mode, err, c.connected)
		}
	}
}

func TestFailedUpdatedWorkspaceReleasesOnlyExactClaim(t *testing.T) {
	for _, mode := range []string{"exact", "wrong build", "wrong generation", "wrong alias", "revoked", "not applying"} {
		t.Run(mode, func(t *testing.T) {
			c := newReceiverClient()
			c.status.State = "APPLYING"
			c.status.Generation = localapi.AgentGeneration
			v := WorkspaceUpdateLaunch{Alias: "B", Revision: c.status.Revision}
			switch mode {
			case "wrong build":
				v.Revision = strings.Repeat("e", 40)
			case "wrong generation":
				c.status.Generation--
			case "wrong alias":
				v.Alias = "other"
			case "revoked":
				c.peers[0].Revoked = true
			case "not applying":
				c.status.State = "READY"
			}
			got := ReportFailedUpdatedWorkspace(context.Background(), c, v)
			if got != (mode == "exact") || (c.failed == 1) != (mode == "exact") {
				t.Fatalf("incorrect failed-apply report: sent=%d result=%t", c.failed, got)
			}
		})
	}
}

func TestWorkspaceUpdateHandoffSerializesRecovery(t *testing.T) {
	c := newReceiverClient()
	b := NewDesktopLifecycle(context.Background(), nil, nil, nil)
	receiver := NewWorkspaceUpdateReceiver(context.Background(), func() (UpdateSettingsClient, error) { return c, nil }, func(string, string, string, string) error {
		if b.gate.TryLock() {
			b.gate.Unlock()
			t.Fatal("unserialized update")
		}
		return nil
	})
	if !b.ApplyReceivedUpdate(receiver) || !b.stopped.Load() {
		t.Fatal("recovery left running")
	}
}
