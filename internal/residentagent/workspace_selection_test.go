//go:build linux || windows

package residentagent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func selectionFixture(t *testing.T, ctx context.Context) ([]pairNode, []pairNode, SelectionReview) {
	t.Helper()
	src, dst := handoffNodes(t, ctx)
	for i := range src {
		src[i].run.Review.Send.Text = true
		src[i].run.Review.Send.Files = true
		dst[i].run.Review.Receive = src[i].run.Review.Send
	}
	runPair(t, ctx, src[0], dst[0], "clean")
	d := pairState(t, src[0]).Document
	p, _, err := src[0].operations.importProposal()
	if err != nil {
		t.Fatal(err)
	}
	local, err := src[0].pairing.identities.OpenTransport(transport.AuthenticatedPeerListener, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	lk, err := transport.ProductKeyFingerprint(local.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := dst[1].pairing.identities.OpenTransport(transport.AuthenticatedPeerConnector, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rk, err := transport.ProductKeyFingerprint(remote.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	ac, err := p.PairDocument(src[1].run.Review, d.Devices[d.Local].Key, lk, rk)
	if err != nil {
		t.Fatal(err)
	}
	for id, device := range ac.Devices {
		d.Devices[id] = device
	}
	for id, display := range ac.Displays {
		d.Displays[id] = display
	}
	d.Spaces[ac.Active] = ac.Spaces[ac.Active]
	c := v1.Selection{Before: d, Target: ac.Active, Attempt: 1}
	hash, err := c.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return src, dst, SelectionReview{c, hash}
}

func TestWorkspaceSelection(t *testing.T) {
	for _, mode := range []string{"roundtrip", "offline", "conflict", "interrupted", "uncertain"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			src, dst, review := selectionFixture(t, ctx)
			hub := src[0].operations
			initial := review.Change.Before
			old := initial.Displays[src[0].run.Review.RemoteDisplay].Device
			calls := 0
			var stranded bool
			var waiting chan error
			join := func() {
				if waiting != nil {
					if err := <-waiting; err != nil && !stranded {
						t.Fatal("participant", err)
					}
					waiting = nil
				}
			}
			dial := func(_ context.Context, id string) (net.Conn, PairRun, error) {
				join()
				calls++
				if stranded && (mode == "offline" && id == old || mode == "interrupted" && calls == 4) {
					return nil, PairRun{}, errors.New("offline")
				}
				i := 0
				if id != old {
					i = 1
				}
				remote := review
				if stranded && mode == "conflict" && i == 1 {
					remote.Change.Before = remote.Change.Before.Clone()
					space := remote.Change.Before.Spaces[remote.Change.Target]
					space.Grants[0].Text = false
					space.Grants[1].Text = false
					remote.Approved, _ = remote.Change.Digest()
				}
				left, right := net.Pipe()
				done := make(chan error, 1)
				waiting = done
				go func() { done <- dst[i].operations.AcceptSelection(ctx, right, dst[i].run, remote) }()
				return left, src[i].run, nil
			}
			apply := func(abort, success bool) {
				t.Helper()
				err := hub.SelectWorkspace(ctx, review, dial, abort)
				join()
				if (err == nil) != success || ctx.Err() != nil {
					t.Fatalf("switch abort=%t calls=%d: %v", abort, calls, err)
				}
			}
			if mode == "roundtrip" {
				tx, rx := src[0], dst[0]
				actions := make(chan control.InputAction, 1)
				actions <- control.InputAction{Kind: control.InputKeyDown, Code: 30}
				tx.run.Actions, tx.run.Sending = actions, true
				port := &pairPort{make(chan uint32, 1), make(chan uint32, 1)}
				rx.run.Port = port
				left, right := net.Pipe()
				end := make(chan error, 2)
				go func() { end <- tx.operations.RunWorkspacePair(ctx, left, tx.run) }()
				go func() { end <- rx.operations.RunWorkspacePair(ctx, right, rx.run) }()
				select {
				case <-port.down:
				case e := <-end:
					t.Fatal(e)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				original := dial
				dial = func(ctx context.Context, id string) (net.Conn, PairRun, error) {
					if calls == 0 {
						if e := <-end; e != nil {
							t.Fatal(e)
						}
						if e := <-end; e != nil {
							t.Fatal(e)
						}
						if len(port.up) != 1 || <-port.up != 30 {
							t.Fatal("voted before release")
						}
					}
					return original(ctx, id)
				}
			}
			if mode == "uncertain" {
				runPair(t, ctx, src[0], dst[0], "drop")
				apply(false, false)
				if calls != 0 || !pairState(t, src[0]).Outstanding {
					t.Fatal("lost release accepted")
				}
				return
			}
			if mode != "roundtrip" {
				stranded = true
				apply(false, false)
				state := pairState(t, src[0])
				if state.Selection == nil {
					t.Fatal("missing decision")
				}
				runPair(t, ctx, src[0], dst[0], "reject")
				runPair(t, ctx, src[1], dst[1], "reject")
				stranded = false
				if mode == "interrupted" {
					if state.Selection.Phase != appsettings.SelectionCommit {
						t.Fatal(state.Selection.Phase)
					}
					apply(true, false)
					review = SelectionReview{state.Selection.Change, state.Selection.Digest}
				} else {
					if state.Selection.Phase != appsettings.SelectionPrepared {
						t.Fatal(state.Selection.Phase)
					}
					apply(true, true)
					scope, _ := initial.HandoffDigest()
					src[0].run.Scope, dst[0].run.Scope = scope, scope
					runPair(t, ctx, src[0], dst[0], "clean")
					apply(false, false)
					review.Change.Attempt++
					review.Approved, _ = review.Change.Digest()
				}
			}
			apply(false, true)
			apply(false, true)
			next, err := pairState(t, src[0]).Selection.Current()
			if err != nil || next.Active != review.Change.Target || next.Revision != initial.Revision+1 {
				t.Fatal("wrong active view", err)
			}
			scope, _ := next.HandoffDigest()
			for _, n := range dst {
				s := pairState(t, n)
				if s.Selection == nil || s.Selection.Digest != review.Approved || s.Selection.Phase != appsettings.SelectionApplied {
					t.Fatal("divergent decision")
				}
			}
			runPair(t, ctx, src[0], dst[0], "reject")
			for i := range src {
				src[i].run.Scope = scope
				dst[i].run.Scope = scope
			}
			runPair(t, ctx, src[0], dst[0], "reject")
			runPair(t, ctx, src[1], dst[1], "clean")
			if mode == "roundtrip" {
				for _, kind := range []string{"file", "text"} {
					selectionObject(t, ctx, src[0], dst[0], kind, false, nil)
					selectionObject(t, ctx, src[1], dst[1], kind, true, func() {
						c := v1.Selection{Before: next, Target: initial.Active, Attempt: 2}
						digest, _ := c.Digest()
						if hub.SelectWorkspace(ctx, SelectionReview{c, digest}, dial, false) == nil {
							t.Fatal("switched during publication")
						}
					})
				}
			}
			apply(true, false)
			previous := review
			review.Change = v1.Selection{Before: next, Target: initial.Active, Attempt: previous.Change.Attempt + 1}
			review.Approved, _ = review.Change.Digest()
			apply(false, true)
			runPair(t, ctx, src[1], dst[1], "reject")
			back, err := pairState(t, src[0]).Selection.Current()
			if err != nil || back.Active != initial.Active || back.Revision != initial.Revision+2 {
				t.Fatal("rollback did not advance")
			}
			scope, _ = back.HandoffDigest()
			src[0].run.Scope, dst[0].run.Scope = scope, scope
			runPair(t, ctx, src[0], dst[0], "clean")
			review = previous
			apply(false, false)
		})
	}
}

func selectionObject(t *testing.T, ctx context.Context, tx, rx pairNode, kind string, want bool, whilePublishing func()) {
	t.Helper()
	data := []byte("workspace content")
	sum := sha256.Sum256(data)
	offer := PairTransfer{ID: v1.SeedID("item", kind), Format: kind, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	received := offer
	offer.Source = bytes.NewReader(data)
	f, err := os.CreateTemp(t.TempDir(), "stage")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	received.Staging = f
	saved := false
	received.Publish = func(context.Context) error {
		saved = true
		if whilePublishing != nil {
			whilePublishing()
		}
		return nil
	}
	tx.run.Sending = true
	tx.run.Transfer, rx.run.Transfer = &offer, &received
	left, right := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- tx.operations.RunWorkspacePair(ctx, left, tx.run) }()
	re := rx.operations.RunWorkspacePair(ctx, right, rx.run)
	se := <-done
	if (re == nil) != want || (se == nil) != want || saved != want {
		t.Fatal("object scope", kind, want, se, re)
	}
}

type crashMember struct {
	Base, Profile string
	Review        v1.PairReview
	Stage         uint64
	Operation     string
}
type crashSelection struct {
	Review  SelectionReview
	Members []crashMember
}

func TestWorkspaceSelectionCrash(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if path := os.Getenv("KRASIS_TEST_SELECTION_CRASH"); path != "" {
		data, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		var plan crashSelection
		if e = json.Unmarshal(data, &plan); e != nil {
			t.Fatal(e)
		}
		var nodes []pairNode
		for _, m := range plan.Members {
			paths, identity, created, e := productidentity.BootstrapWindows(m.Profile, time.Now())
			if e != nil || created {
				t.Fatal("identity", e)
			}
			trust, e := truststore.New(paths.Trust)
			if e != nil {
				t.Fatal(e)
			}
			o, e := New(ctx, identity.Public(), nil, nil, trust)
			if e != nil {
				t.Fatal(e)
			}
			o.localAppData = m.Base
			o.credentials, e = productidentity.New(paths.Identity)
			if e != nil {
				t.Fatal(e)
			}
			nodes = append(nodes, pairNode{flowNode{operations: o}, PairRun{Stage: m.Stage, Review: m.Review, Operation: m.Operation}})
		}
		calls := 0
		var prev chan error
		e = nodes[0].operations.SelectWorkspace(ctx, plan.Review, func(_ context.Context, id string) (net.Conn, PairRun, error) {
			if prev != nil {
				if e := <-prev; e != nil {
					t.Fatal(e)
				}
			}
			calls++
			if calls == 4 {
				os.Exit(42)
			}
			i := 0
			if id != plan.Review.Change.Before.Displays[nodes[0].run.Review.RemoteDisplay].Device {
				i = 1
			}
			a, b := net.Pipe()
			n := nodes[i+2]
			done := make(chan error, 1)
			prev = done
			go func() { done <- n.operations.AcceptSelection(ctx, b, n.run, plan.Review) }()
			return a, nodes[i].run, nil
		}, false)
		t.Fatal("expected crash", e)
	}
	src, dst, review := selectionFixture(t, ctx)
	plan := crashSelection{Review: review}
	for _, n := range append(src, dst...) {
		plan.Members = append(plan.Members, crashMember{n.operations.localAppData, filepath.Dir(filepath.Dir(n.control)), n.run.Review, n.run.Stage, n.run.Operation})
	}
	path := filepath.Join(t.TempDir(), "plan.json")
	raw, e := json.Marshal(plan)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkspaceSelectionCrash$")
	cmd.Env = append(os.Environ(), "KRASIS_TEST_SELECTION_CRASH="+path)
	out, e := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(e, &exit) || exit.ExitCode() != 42 {
		t.Fatal(e, string(out))
	}
	state := pairState(t, src[0])
	if state.Selection == nil || state.Selection.Phase != appsettings.SelectionCommit {
		t.Fatal("decision lost")
	}
	phases := map[string]int{}
	for _, n := range dst {
		phases[pairState(t, n).Selection.Phase]++
	}
	if phases[appsettings.SelectionApplied] != 1 || phases[appsettings.SelectionPrepared] != 1 {
		t.Fatal(phases)
	}
	// Even with correct local scopes, neither link can start before
	// the coordinator has recovered its missing acknowledgement.
	for i := range src {
		view := review.Change.Before.Clone()
		if i == 1 {
			view.Active = review.Change.Target
			view.Revision++
		}
		scope, _ := view.HandoffDigest()
		src[i].run.Scope, dst[i].run.Scope = scope, scope
		runPair(t, ctx, src[i], dst[i], "reject")
		selectionObject(t, ctx, src[i], dst[i], "text", false, nil)
		selectionObject(t, ctx, src[i], dst[i], "file", false, nil)
	}
	recovered := SelectionReview{state.Selection.Change, state.Selection.Digest}
	replies := make(chan error, 2)
	e = src[0].operations.SelectWorkspace(ctx, recovered, func(_ context.Context, id string) (net.Conn, PairRun, error) {
		i := 0
		if id != review.Change.Before.Displays[src[0].run.Review.RemoteDisplay].Device {
			i = 1
		}
		a, b := net.Pipe()
		go func() { replies <- dst[i].operations.AcceptSelection(ctx, b, dst[i].run, recovered) }()
		return a, src[i].run, nil
	}, false)
	if e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e = <-replies; e != nil {
			t.Fatal(e)
		}
	}
	view, e := pairState(t, src[0]).Selection.Current()
	if e != nil || view.Active != review.Change.Target {
		t.Fatal("replay", e)
	}
	scope, _ := view.HandoffDigest()
	for i := range src {
		src[i].run.Scope = scope
		dst[i].run.Scope = scope
	}
	runPair(t, ctx, src[0], dst[0], "reject")
	runPair(t, ctx, src[1], dst[1], "clean")
}

func TestWorkspaceSelectionLiveRetry(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	src, dst, review := selectionFixture(t, ctx)
	hub := src[0].operations
	done := make(chan error, 4)
	dial := func(_ context.Context, id string) (net.Conn, PairRun, error) {
		i := 0
		if id != review.Change.Before.Displays[src[0].run.Review.RemoteDisplay].Device {
			i = 1
		}
		l, r := net.Pipe()
		go func() { done <- dst[i].operations.AcceptSelection(ctx, r, dst[i].run, review) }()
		return l, src[i].run, nil
	}
	if e := hub.SelectWorkspace(ctx, review, dial, false); e != nil {
		t.Fatal(e)
	}
	for range 4 {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	view, e := pairState(t, src[0]).Selection.Current()
	if e != nil {
		t.Fatal(e)
	}
	scope, _ := view.HandoffDigest()
	tx, rx := src[1], dst[1]
	tx.run.Scope, rx.run.Scope = scope, scope
	actions := make(chan control.InputAction, 2)
	tx.run.Sending, tx.run.Actions = true, actions
	port := &pairPort{make(chan uint32, 2), make(chan uint32, 2)}
	rx.run.Port = port
	l, r := net.Pipe()
	go func() { done <- tx.operations.RunWorkspacePair(ctx, l, tx.run) }()
	go func() { done <- rx.operations.RunWorkspacePair(ctx, r, rx.run) }()
	for _, key := range []uint32{30, 31} {
		actions <- control.InputAction{Kind: control.InputKeyDown, Code: key}
		select {
		case got := <-port.down:
			if got != key {
				t.Fatal(got)
			}
		case err := <-done:
			t.Fatal("unexpected disconnect", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if err := hub.SelectWorkspace(ctx, review, dial, false); err != nil || len(port.up) != 0 {
			t.Fatal("retry released live input", err)
		}
	}
	close(actions)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if len(port.up) != 2 {
		t.Fatal("cleanup")
	}
}
