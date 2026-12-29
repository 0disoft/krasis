package productpanel

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
)

func TestPreparedUpdateChild(t *testing.T) {
	if len(os.Args) < 4 || os.Args[3] != PrepareUpdateArgument {
		return
	}
	v, err := ParseWorkspaceUpdateLaunch(os.Args[4:])
	if err != nil || v.WaitPID != uint32(os.Getppid()) {
		os.Exit(2)
	}
	pins, starts := 0, 0
	s := Startup{Revision: v.Revision, pinStart: func(peer string) (func() error, func(), error) {
		pins++
		return func() error { starts++; return nil }, func() { pins-- }, nil
	}}
	installerPins := 0
	s.prepareInstaller = func() func() {
		installerPins++
		return func() { installerPins-- }
	}
	err = s.WithPreparedUpdate(t.Context(), v, os.Stdin, os.Stdout, func(candidate Startup) error {
		if _, _, err := candidate.pinStart("changed"); err == nil {
			os.Exit(3)
		}
		start, release, err := candidate.pinStart(v.Fingerprint)
		if err != nil || pins != 1 || installerPins != 1 {
			os.Exit(4)
		}
		defer release()
		return start()
	})
	if installerPins == 0 && pins == 0 && ((err == nil && starts == 1 && os.Getenv("EXPECT_COMMIT") == "true") ||
		(errors.Is(err, io.EOF) && starts == 0 && os.Getenv("EXPECT_COMMIT") == "false")) {
		os.Exit(0)
	}
	os.Exit(5)
}

func TestReplacementProcessRequiresCommit(t *testing.T) {
	for _, decision := range []string{"true", "false"} {
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0])
		cmd.Env = append(os.Environ(), "EXPECT_COMMIT="+decision)
		pipe, err := prepareReplacement(ctx, cmd, strings.Repeat("b", 40), BridgePeer{Alias: "peer", Fingerprint: strings.Repeat("a", 64)}, func(c *exec.Cmd) error {
			c.Args = append([]string{c.Path, "-test.run=^TestPreparedUpdateChild$", "--"}, c.Args[1:]...)
			return c.Start()
		})
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if decision == "true" {
			if _, err := pipe.Write([]byte{handoffCommit}); err != nil {
				t.Error(err)
			}
		}
		pipe.Close()
		err = cmd.Wait()
		cancel()
		if err != nil {
			t.Fatalf("commit=%s: %v", decision, err)
		}
	}
}

type preparingClient struct {
	activeReleaseClient
	transferring bool
}

func (c *preparingClient) DeviceFilesReadyForMaintenance(context.Context) bool {
	return !c.transferring
}

func TestPreparedUpdateRechecksBeforePause(t *testing.T) {
	for _, scenario := range []string{"ready", "replaced", "transfer", "failed", "claim refused"} {
		t.Run(scenario, func(t *testing.T) {
			fake := &fakeClient{state: "CONNECTED", peers: []localapi.TrustedPeer{{Alias: "peer", Fingerprint: strings.Repeat("a", 64)}}}
			c := &preparingClient{activeReleaseClient: activeReleaseClient{releaseClient{fakeClient: fake, refuse: scenario == "claim refused"}}}
			b := NewDesktopLifecycle(t.Context(), func() (Client, error) { return c, nil }, nil, nil)
			prepared, committed := false, false
			ok := b.applyReleaseWithPause(localapi.AgentGeneration+1, strings.Repeat("b", 40), func(peer BridgePeer) error {
				if !prepared || !c.claimed || fake.state != "LOCAL" {
					t.Fatal("premature activation")
				}
				committed = true
				return nil
			}, true, func(ctx context.Context, peer BridgePeer) error {
				if fake.disconnects != 0 || c.claimed || peer.Fingerprint != fake.peers[0].Fingerprint {
					t.Fatal("preparation interrupted session")
				}
				prepared = true
				switch scenario {
				case "replaced":
					fake.peers[0].Fingerprint = strings.Repeat("c", 64)
				case "transfer":
					c.transferring = true
				case "failed":
					return errHandoff
				}
				return nil
			})
			if !prepared || ok != (scenario == "ready") || committed != ok {
				t.Fatal("unexpected handoff")
			}
			if scenario == "claim refused" {
				if fake.connects != 1 || fake.disconnects != 1 {
					t.Fatal("claim failure did not resume")
				}
			} else if !ok && fake.disconnects != 0 {
				t.Fatal("interrupted connection")
			}
		})
	}
}

func TestIdlePreparationKeepsSessionUntilFreshApproval(t *testing.T) {
	for _, scenario := range []string{"idle", "input resumed", "pair changed", "preparation failed", "claim refused"} {
		t.Run(scenario, func(t *testing.T) {
			fp := strings.Repeat("a", 64)
			fake := &fakeClient{state: "CONNECTED", peers: []localapi.TrustedPeer{{Alias: "peer", Fingerprint: fp}}}
			c := &unattendedReleaseClient{activeReleaseClient: activeReleaseClient{releaseClient{fakeClient: fake, refuse: scenario == "claim refused"}}, idle: true}
			b := NewDesktopLifecycle(t.Context(), func() (Client, error) { return c, nil }, nil, nil)
			prepared, committed := false, false
			prepare := func(_ context.Context, peer BridgePeer) error {
				if c.attempts != 0 || fake.state != "CONNECTED" || c.claimed || peer.Fingerprint != fp {
					t.Fatal("preparation must run before the idle decision")
				}
				prepared = true
				switch scenario {
				case "input resumed":
					c.idle = false
				case "pair changed":
					fake.peers[0].Fingerprint = strings.Repeat("c", 64)
				case "preparation failed":
					return errHandoff
				}
				return nil
			}
			applied := b.applyReleaseWithPause(localapi.AgentGeneration+1, strings.Repeat("b", 40), func(peer BridgePeer) error {
				if !prepared || !c.claimed || fake.state != "LOCAL" || peer.Fingerprint != fp {
					t.Fatal("activation without a matching claim")
				}
				committed = true
				return nil
			}, false, prepare)
			if !prepared || committed != applied || applied != (scenario == "idle") {
				t.Fatal("unexpected idle handoff")
			}
			if scenario == "pair changed" || scenario == "preparation failed" {
				if c.attempts != 0 {
					t.Fatal("requested pause despite failed preflight")
				}
			} else if c.attempts != 1 || c.peer != fp {
				t.Fatal("missing final peer-specific idle check")
			}
			if scenario == "claim refused" {
				if fake.disconnects != 1 || fake.connects != 1 || c.claimed {
					t.Fatal("failed claim did not resume")
				}
			} else if !applied && (fake.disconnects != 0 || fake.state != "CONNECTED") {
				t.Fatal("interrupted an active session")
			}
		})
	}
}
