package residentagent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/truststore"
)

func TestIdleMaintenanceRequiresCurrentPairBothIdleAndNoLease(t *testing.T) {
	fp := strings.Repeat("b", 64)
	for _, tc := range []struct {
		name      string
		local     time.Duration
		peerIdle  bool
		leaseFree bool
		samePeer  bool
		allow     bool
	}{
		{"ready", 0, true, true, true, true},
		{"recent input or stale local sample", -3 * time.Second, true, true, true, false},
		{"unknown or busy peer", 0, false, true, true, false},
		{"native lease in flight", 0, true, false, true, false},
		{"different peer", 0, true, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			started := make(chan struct{}, 1)
			causes := make(chan error, 1)
			o := testOperations(t, func(ctx context.Context, _ string, observer agent.SupervisorObserver) error {
				s := observer.(*sessionObserver)
				s.observeMaintenanceLease(func() bool { return tc.leaseFree }, func(stop func()) bool {
					if tc.leaseFree {
						stop()
					}
					return tc.leaseFree
				})
				s.ObserveSupervisor(agent.SupervisorSnapshot{State: agent.SupervisorActive})
				started <- struct{}{}
				<-ctx.Done()
				causes <- context.Cause(ctx)
				return context.Cause(ctx)
			})
			defer o.Close(ctx)
			o.localAppData = t.TempDir()
			o.trust = &stubTrustStore{document: truststore.Document{
				Peers: []truststore.PeerRecord{{Alias: "peer", Fingerprint: fp}},
			}}
			o.peerMaintenanceIdle = func(peer string, _ time.Time) bool { return peer == fp && tc.peerIdle }
			r, err := o.Connect(ctx, localapi.OperationRequest{PeerAlias: "peer", Fingerprint: fp})
			if err != nil || r.Code != "connect_started" {
				t.Fatalf("setup: %+v, %v", r, err)
			}
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("session did not report ready")
			}
			at := time.Now().Add(tc.local)
			o.desktopIdle.sample.Store(&at)
			peer := fp
			if !tc.samePeer {
				peer = strings.Repeat("c", 64)
			}
			if tc.samePeer && o.aptIdle() != tc.allow {
				t.Fatal("APT readiness disagrees with input lease or idle samples")
			}
			r, err = o.Disconnect(ctx, localapi.OperationRequest{IdleMaintenancePeer: peer, MaintenanceStop: true})
			if err != nil || (r.Code == "disconnected") != tc.allow {
				t.Fatalf("idle pause: %+v, %v", r, err)
			}
			if tc.allow {
				if cause := <-causes; cause != agent.ErrIdleMaintenance {
					t.Fatalf("wrong cancellation cause %v", cause)
				}
				resume, err := appsettings.LoadResume(o.localAppData)
				if err != nil || resume.ManualStop || resume.Alias != "peer" || resume.Fingerprint != fp {
					t.Fatal("idle maintenance lost or changed the authorized pairing", err)
				}
				v, _ := o.Status(ctx)
				if v.State != "LOCAL" {
					t.Fatal("handoff did not observe a retired session", v.State)
				}
				again, err := o.Connect(ctx, localapi.OperationRequest{
					PeerAlias: resume.Alias, Fingerprint: resume.Fingerprint, AutomaticResume: true,
				})
				if err != nil || again.Code != "connect_started" {
					t.Fatalf("saved pairing could not resume after maintenance: %+v, %v", again, err)
				}
				select {
				case <-started:
				case <-ctx.Done():
					t.Fatal("original pairing did not resume")
				}
				if v, _ := o.Status(ctx); v.State != "CONNECTED" || v.PeerAlias != resume.Alias {
					t.Fatal("resumed session did not return to the same peer", v.State)
				}
			} else {
				v, _ := o.Status(ctx)
				if v.State != "CONNECTED" {
					t.Fatal("refusal disturbed the session", v.State)
				}
			}
		})
	}
}

func TestFileAccelerationNeedsFreshDesktopAndNoRemoteLease(t *testing.T) {
	o := &Operations{root: t.Context()}
	if o.fileInputIdle() {
		t.Fatal("unknown desktop state allowed faster transfers")
	}
	stale := time.Now().Add(-2 * maintenanceSampleAge)
	o.desktopIdle.fileSample.Store(&stale)
	if o.fileInputIdle() {
		t.Fatal("stale desktop state allowed faster transfers")
	}
	fresh := time.Now()
	o.desktopIdle.fileSample.Store(&fresh)
	if !o.fileInputIdle() {
		t.Fatal("an idle local desktop could not accelerate")
	}
	o.sessionDone = make(chan struct{})
	o.sessionState = "CONNECTED"
	o.maintenanceLeaseIdle = func() bool { return false }
	if o.fileInputIdle() {
		t.Fatal("an active remote lease allowed faster transfers")
	}
	o.maintenanceLeaseIdle = func() bool { return true }
	if !o.fileInputIdle() {
		t.Fatal("a connected peer with local input idle could not accelerate")
	}
}

func TestProgressHoldRequiresCurrentEvidence(t *testing.T) {
	now := time.Now()
	o := &Operations{sessionState: "CONNECTED", sessionFingerprint: "peer", maintenanceLeaseIdle: func() bool { return true }, peerMaintenanceIdle: func(string, time.Time) bool { return false }}
	if o.maintenanceHold("peer") != "" {
		t.Fatal("missing measurement reported as activity")
	}
	o.desktopIdle.active.Store(&now)
	if o.maintenanceHold("peer") != "INPUT" || o.maintenanceHold("other") != "" {
		t.Fatal("hold scope")
	}
	old := now.Add(-time.Minute)
	o.desktopIdle.active.Store(&old)
	if o.maintenanceHold("peer") != "" {
		t.Fatal("stale evidence")
	}
	o.desktopIdle.sample.Store(&now)
	if o.maintenanceHold("peer") != "PEER" {
		t.Fatal("peer not ready")
	}
	o.maintenanceLeaseIdle = func() bool { return false }
	if o.maintenanceHold("peer") != "INPUT" {
		t.Fatal("active input lease")
	}
}
