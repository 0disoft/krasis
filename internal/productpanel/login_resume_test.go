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

func TestLoginResumeSeparatesReadFailuresAndNeverReplaysConnection(t *testing.T) {
	for _, mode := range []string{"invalid", "unavailable", "transient", "missing", "manual stop", "changed", "duplicate", "lost reply", "cancelled read"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				fp := strings.Repeat("a", 64)
				value := BridgeSnapshot{State: "LOCAL", Code: "ok", Peers: []BridgePeer{{Alias: "B", Fingerprint: fp}}}
				if mode == "changed" {
					value.Peers[0].Fingerprint = strings.Repeat("b", 64)
				}
				if mode == "duplicate" {
					value.Peers = append(value.Peers, value.Peers[0])
				}
				reads, connects := 0, 0
				result := ResumeAtLogin(ctx, value, func() (appsettings.Resume, error) {
					reads++
					peer := appsettings.Resume{Alias: "B", Fingerprint: fp}
					switch mode {
					case "invalid":
						return appsettings.Resume{}, appsettings.ErrInvalidResume
					case "unavailable":
						return appsettings.Resume{}, errors.New("private path: read unavailable")
					case "transient":
						if reads < 3 {
							return appsettings.Resume{}, errors.New("sharing violation")
						}
					case "missing":
						return appsettings.Resume{}, nil
					case "manual stop":
						return appsettings.Resume{ManualStop: true}, nil
					case "cancelled read":
						cancel()
					}
					return peer, nil
				}, func(alias, fingerprint string) BridgeSnapshot {
					connects++
					if alias != "B" || fingerprint != fp {
						t.Fatal("lost pinned identity")
					}
					if mode == "lost reply" {
						return bridgeFailure("outcome_unknown")
					}
					return BridgeSnapshot{State: "CONNECTING", Code: "ok"}
				})
				wantCode, wantReads, wantConnects := "ok", 1, 0
				switch mode {
				case "invalid":
					wantCode = "startup_resume_settings_invalid"
				case "unavailable":
					wantCode, wantReads = "startup_resume_settings_unavailable", 3
				case "transient":
					wantReads, wantConnects = 3, 1
				case "changed", "duplicate":
					wantCode = "stale_peer"
				case "lost reply":
					wantCode, wantConnects = "outcome_unknown", 1
				case "cancelled read":
					wantCode = "cancelled"
				}
				if result.Code != wantCode || reads != wantReads || connects != wantConnects {
					t.Fatal(mode, result, reads, connects)
				}
			})
		})
	}
}

func TestLoginResumeFailureRemainsVisibleUntilExplicitConnection(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	b.updatedResume = nil
	for _, code := range []string{"startup_resume_settings_invalid", "startup_resume_settings_unavailable"} {
		b.save(BridgeSnapshot{State: "LOCAL", Code: code})
		b.tick(now)
		if b.Refresh().Code != code || c.connects != 0 {
			t.Fatal("login failure erased by polling", b.Refresh())
		}
	}
	if v := b.Connect("B", c.peers[0].Fingerprint); v.Code != "ok" {
		t.Fatal(v)
	}
}

func TestLifecycleResumeHasOneSenderAcrossStartupAndUpdate(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	loads := 0
	b.StartupResume = func(ctx context.Context, v BridgeSnapshot) BridgeSnapshot {
		return ResumeAtLogin(ctx, v, func() (appsettings.Resume, error) {
			loads++
			return appsettings.Resume{Alias: "B", Fingerprint: c.peers[0].Fingerprint}, nil
		}, NewDesktopBridge(ctx, b.open).Resume)
	}
	ctx := context.Background()
	b.initialize(ctx, NewDesktopBridge(ctx, b.open).Refresh())
	if loads != 0 || c.connects != 0 {
		t.Fatal("ordinary startup stole the update continuation", loads, c.connects)
	}
	b.tick(now)
	if c.connects != 1 || !b.updatedResume.accepted {
		t.Fatal("pinned update did not dispatch exactly once", b.Refresh(), c.connects)
	}
	c.state, c.stopReason = "LOCAL", localapi.StopReasonInputPermissionExpired
	b.tick(now.Add(7 * time.Second))
	b.tick(now.Add(90 * time.Second))
	if v := b.Refresh(); v.Code != "ok" || v.StopReason != localapi.StopReasonInputPermissionExpired || c.connects != 1 || !b.recovery.blocked {
		t.Fatal("timeout was obscured or replayed", v, c.connects)
	}
}

func TestAmbiguousLoginResumeBlocksScheduledRestartAndLaterResume(t *testing.T) {
	b, c, now := newResumeTest(t, nil)
	b.updatedResume = nil
	c.uncertain = true
	loads, starts := 0, 0
	ctx := context.Background()
	b.StartupResume = func(ctx context.Context, v BridgeSnapshot) BridgeSnapshot {
		return ResumeAtLogin(ctx, v, func() (appsettings.Resume, error) {
			loads++
			return appsettings.Resume{Alias: "B", Fingerprint: c.peers[0].Fingerprint}, nil
		}, NewDesktopBridge(ctx, b.open).Resume)
	}
	b.initialize(ctx, NewDesktopBridge(ctx, b.open).Refresh())
	c.state = "LOCAL"
	if v := b.runSavedResume(ctx, NewDesktopBridge(ctx, b.open).Refresh(), b.StartupResume); v.Code != "outcome_unknown" {
		t.Fatal("idle status let another sender take ownership", v)
	}
	open := b.open
	b.open = func() (Client, error) { return nil, localapi.ErrUnavailable }
	b.ScheduledRecover(func() bool { return true }, func(context.Context) error { starts++; return nil }, b.StartupResume)
	if c.connects != 1 || loads != 1 || starts != 0 {
		t.Fatal("scheduled recovery replayed or restarted after an ambiguous send", c.connects, loads, starts)
	}
	b.open = open
	c.state = "CONNECTED"
	b.tick(now)
	if v := b.Refresh(); v.Code != "ok" || b.recovery.uncertain || c.connects != 1 {
		t.Fatal("the confirmed pinned connection did not resolve the fence", v)
	}
}

func TestPackageResumeDoesNotReplayAndExplicitConnectionSupersedesIt(t *testing.T) {
	b, c, _ := newResumeTest(t, nil)
	ctx := context.Background()
	bridge := NewDesktopBridge(ctx, b.open)
	var s SavedResume
	loads, wakes := 0, 0
	load := func() (appsettings.Resume, error) {
		loads++
		return appsettings.Resume{Alias: "B", Fingerprint: c.peers[0].Fingerprint}, nil
	}
	wake := func(string) { wakes++ }
	if v := s.Run(ctx, bridge, load, wake); v.Code != "ok" || v.State != "CONNECTING" {
		t.Fatal(v)
	}
	c.state = "LOCAL"
	if v := s.Run(ctx, bridge, load, wake); v.Code != "outcome_unknown" || c.connects != 1 || loads != 1 || wakes != 1 {
		t.Fatal("second package callback replayed the saved intent", v, c.connects, loads, wakes)
	}
	c.peers[0].Fingerprint = strings.Repeat("e", 64)
	if v := s.Run(ctx, bridge, load, wake); v.Code != "stale_peer" || c.connects != 1 {
		t.Fatal("changed trust was reused", v, c.connects)
	}
	if v := s.Explicit(func() BridgeSnapshot { return bridge.Connect("B", c.peers[0].Fingerprint) }); v.Code != "ok" || c.connects != 2 {
		t.Fatal("explicit action could not supersede automatic ownership", v, c.connects)
	}
}
