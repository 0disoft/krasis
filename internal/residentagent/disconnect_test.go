package residentagent

import (
	"context"
	"errors"
	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/transport"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type disconnectTestConnection struct {
	agent.Connection
	frames       []transport.Frame
	closed       int
	blocked      bool
	readProgress func(int, time.Time)
}

func (c *disconnectTestConnection) SetReadProgressObserver(observer func(int, time.Time)) {
	c.readProgress = observer
}

func TestDisconnectConnectionForwardsReadProgressObserver(t *testing.T) {
	raw := &disconnectTestConnection{}
	connection := &disconnectConnection{Connection: raw}
	var observed int
	connection.SetReadProgressObserver(func(count int, _ time.Time) { observed += count })
	if raw.readProgress == nil {
		t.Fatal("read progress observer was not forwarded")
	}
	raw.readProgress(3, time.Now())
	if observed != 3 {
		t.Fatalf("read progress=%d", observed)
	}
}

func (c *disconnectTestConnection) WriteFrameContext(ctx context.Context, frame transport.Frame) error {
	if c.blocked {
		<-ctx.Done()
		return ctx.Err()
	}
	c.frames = append(c.frames, frame)
	return nil
}
func (c *disconnectTestConnection) Close() error { c.closed++; return nil }

func TestDisconnectNotificationIsIntentionalBoundedAndOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, cause := range []error{errLocalDisconnect, context.Canceled, errors.New("trust expired")} {
			for _, blocked := range []bool{false, true} {
				ctx, cancel := context.WithCancelCause(context.Background())
				cancel(cause)
				raw := &disconnectTestConnection{blocked: blocked}
				connection := &disconnectConnection{Connection: raw, intent: ctx}
				start := time.Now()
				// Mutex waits are not durably blocked in synctest. Exercise
				// the fake deadline without competing Once callers, then
				// verify concurrent/idempotent close independently below.
				if blocked {
					if err := connection.Close(); err != nil {
						t.Fatal(err)
					}
				}
				var workers sync.WaitGroup
				for range 3 {
					workers.Go(func() {
						if err := connection.Close(); err != nil {
							t.Error(err)
						}
					})
				}
				workers.Wait()
				if raw.closed != 1 || time.Since(start) > 500*time.Millisecond {
					t.Fatalf("close=%d duration=%s", raw.closed, time.Since(start))
				}
				want := 0
				if cause == errLocalDisconnect && !blocked {
					want = 1
				}
				if len(raw.frames) != want {
					t.Fatalf("cause=%v frames=%v", cause, raw.frames)
				}
				if want == 1 && (raw.frames[0].Kind != transport.MessageDisconnect || len(raw.frames[0].Payload) != 0) {
					t.Fatal("invalid stop frame")
				}
			}
		}
	})
}

func TestProtectedInputDoesNotSendManualDisconnectFrame(t *testing.T) {
	// The protected stop cancels the session context, not the manual-stop
	// intent. A peer must see transport loss and enter its existing retry path.
	raw := &disconnectTestConnection{}
	connection := &disconnectConnection{Connection: raw, intent: context.Background()}
	if err := connection.Close(); err != nil {
		t.Fatal(err)
	}
	if raw.closed != 1 || len(raw.frames) != 0 {
		t.Fatalf("protected close=%d frames=%d", raw.closed, len(raw.frames))
	}
}

func TestMaintenanceStopPreservesPeerReconnect(t *testing.T) {
	for _, tc := range []struct {
		name        string
		maintenance bool
		wantFrames  int
	}{
		{name: "application update", maintenance: true},
		{name: "user disconnect", wantFrames: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := &disconnectTestConnection{}
			operations := testOperations(t, func(ctx context.Context, _ string, _ agent.SupervisorObserver) error {
				<-ctx.Done()
				connection := &disconnectConnection{Connection: raw, intent: ctx}
				return errors.Join(ctx.Err(), connection.Close())
			})
			if result, err := operations.Connect(t.Context(), localapi.OperationRequest{PeerAlias: "peer"}); err != nil || result.Status != "COMPLETED" {
				t.Fatal(result, err)
			}
			result, err := operations.Disconnect(t.Context(), localapi.OperationRequest{MaintenanceStop: tc.maintenance})
			if err != nil || result.Status != "COMPLETED" || raw.closed != 1 || len(raw.frames) != tc.wantFrames {
				t.Fatalf("stop=%+v error=%v closed=%d frames=%v", result, err, raw.closed, raw.frames)
			}
		})
	}
}

func TestRemoteDisconnectPublishesLocalAndPreservesCleanupErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, cleanupErr := range []error{nil, context.DeadlineExceeded, errors.New("release failed")} {
			operations := testOperations(t, func(context.Context, string, agent.SupervisorObserver) error {
				return errors.Join(peer.ErrPeerDisconnectRequested, cleanupErr)
			})
			if _, err := operations.Connect(context.Background(), localapi.OperationRequest{PeerAlias: "peer"}); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			status, _ := operations.Status(context.Background())
			wantState := "LOCAL"
			if cleanupErr != nil {
				wantState = "FAULTED"
			}
			if status.State != wantState {
				t.Fatalf("state=%s", status.State)
			}
			want := "session_stopped"
			if cleanupErr != nil {
				want = "session_failed"
			}
			if operations.lastCode != want {
				t.Fatalf("outcome=%s want=%s", operations.lastCode, want)
			}
		}
	})
}

func TestConcurrentManualAndPeerDisconnectDoNotHideCleanupFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			cleanupErr error
			wantCode   string
			wantState  string
		}{
			{nil, "disconnected", "LOCAL"},
			{context.DeadlineExceeded, "session_failed", "FAULTED"},
			{errors.New("release failed"), "session_failed", "FAULTED"},
		} {
			o := testOperations(t, func(ctx context.Context, _ string, _ agent.SupervisorObserver) error {
				<-ctx.Done()
				return errors.Join(ctx.Err(), peer.ErrPeerDisconnectRequested, tc.cleanupErr)
			})
			if _, err := o.Connect(t.Context(), localapi.OperationRequest{PeerAlias: "peer"}); err != nil {
				t.Fatal(err)
			}
			res, err := o.Disconnect(t.Context(), localapi.OperationRequest{})
			status, statusErr := o.Status(t.Context())
			if err != nil || statusErr != nil || res.Code != tc.wantCode || status.State != tc.wantState {
				t.Fatalf("cleanup=%v, disconnect=%+v, status=%+v, errors=%v/%v", tc.cleanupErr, res, status, err, statusErr)
			}
		}
	})
}

func TestProductAcquireChecksBeforeReservationAndPublication(t *testing.T) {
	raw := &disconnectTestConnection{}
	failure := errors.New("stale monitor")
	s := &disconnectSource{ConnectionSource: correlationSource{connection: raw}, intent: t.Context(), beforeAcquire: func() error { return failure }}
	if c, err := s.Next(t.Context()); c != nil || !errors.Is(err, failure) {
		t.Fatal(c, err)
	}
	s.beforeAcquire = nil
	checks := 0
	s.beforeReady = func() error {
		checks++
		if checks == 2 {
			return failure
		}
		return nil
	}
	c, err := s.Next(t.Context())
	if err != nil || c == nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	replacement := &disconnectTestConnection{}
	s.ConnectionSource = correlationSource{connection: replacement}
	c, err = s.Next(t.Context())
	if !errors.Is(err, failure) || c != replacement || checks != 2 {
		t.Fatal(c, err, checks)
	}
	if err := c.Close(); err != nil || replacement.closed != 1 {
		t.Fatal(err, replacement.closed)
	}
}
