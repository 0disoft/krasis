//go:build linux || windows

package residentagent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peerupdate"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// One voted space has two direct routes from A. Data goes to B, input to C.
func jobRoster(t *testing.T, ctx context.Context) ([]pairNode, []pairNode, SelectionReview) {
	t.Helper()
	return votedRoster(t, ctx, false)
}

func votedRoster(t *testing.T, ctx context.Context, adjacent bool) ([]pairNode, []pairNode, SelectionReview) {
	t.Helper()
	src, dst, review := selectionFixture(t, ctx)
	d := review.Change.Before
	old, next := d.Spaces[d.Active], d.Spaces[review.Change.Target]
	b := d.Displays[src[0].run.Review.RemoteDisplay].Device
	next.Members[b] = ""
	next.Grants = append(next.Grants, old.Grants...)
	for id, r := range old.Routes {
		r.From.Edge = r.From.Edge.Opposite()
		r.To.Edge = r.To.Edge.Opposite()
		next.Routes[id] = r
	}
	if adjacent {
		for i, edge := range []control.ScreenEdge{"BOTTOM", "TOP"} {
			from, to := src[i].run.Review.RemoteDisplay, src[1-i].run.Review.RemoteDisplay
			span := control.EdgeSpan{Start: 2, End: 98}
			next.Routes[v1.SeedID("route", from+to)] = v1.Route{From: v1.Port{Display: from, Edge: edge, Span: span}, To: v1.Port{Display: to, Edge: edge.Opposite(), Span: span}, Rearm: 64}
		}
	}
	d.Spaces[review.Change.Target] = next
	var e error
	review.Approved, e = review.Change.Digest()
	if e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 4)
	dial := func(_ context.Context, id string) (net.Conn, PairRun, error) {
		i := 0
		if id != b {
			i = 1
		}
		l, r := net.Pipe()
		go func() { done <- dst[i].operations.AcceptSelection(ctx, r, dst[i].run, review) }()
		return l, src[i].run, nil
	}
	if e = src[0].operations.SelectWorkspace(ctx, review, dial, false); e != nil {
		t.Fatal("vote", e)
	}
	for range 4 {
		if e = <-done; e != nil {
			t.Fatal(e)
		}
	}
	view, e := pairState(t, src[0]).Selection.Current()
	if e != nil {
		t.Fatal(e)
	}
	scope, e := view.HandoffDigest()
	if e != nil {
		t.Fatal(e)
	}
	for i := range src {
		src[i].run.Scope = scope
		dst[i].run.Scope = scope
	}
	return src, dst, review
}

func startJobPair(ctx context.Context, a, b pairNode) <-chan error {
	done := make(chan error, 2)
	l, r := net.Pipe()
	go func() { done <- a.operations.RunWorkspacePair(ctx, l, a.run) }()
	go func() { done <- b.operations.RunWorkspacePair(ctx, r, b.run) }()
	return done
}
func jobFile(t *testing.T, a, b pairNode, data []byte, progress func(int64)) (pairNode, pairNode, string) {
	sum := sha256.Sum256(data)
	tx := peerupdate.WorkspaceFile{Name: "independent.bin", Until: time.Now().UTC().Add(5 * time.Minute)}
	rx := tx
	rx.Downloads = t.TempDir()
	send := PairTransfer{Independent: true, ID: v1.SeedID("job", "file"), Format: "file", Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), File: &tx}
	receive := send
	receive.File = &rx
	receive.Verified = progress
	send.Source = bytes.NewReader(data)
	a.run.Sending = true
	a.run.Transfer, b.run.Transfer = &send, &receive
	return a, b, filepath.Join(rx.Downloads, peerupdate.ReceivedDirectory, rx.Name)
}

func TestWorkspaceJobsConcurrent(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	src, dst, _ := jobRoster(t, ctx)
	a, c := src[1], dst[1]
	actions := make(chan control.InputAction, 1)
	port := &pairPort{make(chan uint32, 1), make(chan uint32, 1)}
	a.run.Sending, a.run.Actions, c.run.Port = true, actions, port
	input := startJobPair(ctx, a, c)
	sample := func() time.Duration {
		start := time.Now()
		for _, kind := range []control.InputActionKind{control.InputKeyDown, control.InputKeyUp} {
			ch := port.down
			if kind == control.InputKeyUp {
				ch = port.up
			}
			select {
			case actions <- control.InputAction{Kind: kind, Code: 30}:
			case e := <-input:
				t.Fatal("input", e)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			select {
			case k := <-ch:
				if k != 30 {
					t.Fatal(k)
				}
			case e := <-input:
				t.Fatal("input", e)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		return time.Since(start)
	}
	for range 20 {
		sample()
	}
	baseline := make([]time.Duration, 500)
	for i := range baseline {
		baseline[i] = sample()
	}
	initial, e := appsettings.ReadPairState(a.operations.localAppData)
	if e != nil || !initial.Outstanding {
		t.Fatal(e)
	}
	ready, proceed := make(chan struct{}), make(chan struct{})
	data := bytes.Repeat([]byte("abcd"), 4<<20)
	tx, rx, path := jobFile(t, src[0], dst[0], data, func(pos int64) {
		if pos == 1<<20 {
			close(ready)
			select {
			case <-proceed:
			case <-ctx.Done():
			}
		}
	})
	files := startJobPair(ctx, tx, rx)
	select {
	case <-ready:
	case e := <-files:
		t.Fatal("start", e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	l, r := net.Pipe()
	defer r.Close()
	if e := tx.operations.RunWorkspacePair(ctx, l, tx.run); !errors.Is(e, v1.ErrDenied) {
		t.Fatal("duplicate", e)
	}
	sample()
	close(proceed)
	var loaded []time.Duration
loop:
	for {
		select {
		case e := <-files:
			if e != nil {
				t.Fatal(e)
			}
			break loop
		default:
			loaded = append(loaded, sample())
		}
	}
	if e := <-files; e != nil {
		t.Fatal(e)
	}
	if len(loaded) == 0 {
		t.Fatal("no overlap")
	}
	slices.Sort(baseline)
	slices.Sort(loaded)
	base, load := baseline[len(baseline)*95/100], loaded[len(loaded)*95/100]
	t.Logf("key down/up p95 idle %v, concurrent %v (%d samples, %+.1f%%)", base, load, len(loaded), 100*(float64(load)/float64(base)-1))
	after, e := appsettings.ReadPairState(a.operations.localAppData)
	if e != nil || !after.Outstanding || after.Floor != initial.Floor || after.Selection.Peer != initial.Selection.Peer {
		t.Fatal("lease changed", e)
	}
	got, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(got, data) {
		t.Fatal("wrong file", e)
	}
	sample()
	close(actions)
	for range 2 {
		if e := <-input; e != nil {
			t.Fatal(e)
		}
	}
}

func TestWorkspaceJobsStopBeforePublish(t *testing.T) {
	for _, mode := range []string{"sender-cancel", "receiver-cancel", "revoked", "leave", "wrong-scope", "old-mode"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			defer cancel()
			src, dst, review := jobRoster(t, ctx)
			sending, stopSend := context.WithCancel(ctx)
			defer stopSend()
			receiving, stopReceive := context.WithCancel(ctx)
			defer stopReceive()
			data := bytes.Repeat([]byte("a"), 2<<20)
			at, unblock := make(chan struct{}), make(chan struct{})
			a, b, path := jobFile(t, src[0], dst[0], data, func(pos int64) {
				if pos == int64(len(data)) {
					close(at)
					select {
					case <-unblock:
					case <-ctx.Done():
					}
				}
			})
			if mode == "wrong-scope" {
				a.run.Scope = review.Approved
			}
			if mode == "old-mode" {
				b.run.Transfer.Independent = false
			}
			l, r := net.Pipe()
			sent, received := make(chan error, 1), make(chan error, 1)
			go func() { sent <- a.operations.RunWorkspacePair(sending, l, a.run) }()
			go func() { received <- b.operations.RunWorkspacePair(receiving, r, b.run) }()
			if mode != "wrong-scope" && mode != "old-mode" {
				select {
				case <-at:
				case e := <-sent:
					t.Fatal(e)
				case e := <-received:
					t.Fatal(e)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				switch mode {
				case "sender-cancel":
					stopSend()
				case "receiver-cancel":
					stopReceive()
				case "revoked":
					if _, e := b.pairing.trust.Revoke(b.run.Review.Peer, time.Now()); e != nil {
						t.Fatal(e)
					}
				case "leave":
					view, e := pairState(t, a).Selection.Current()
					if e != nil {
						t.Fatal(e)
					}
					change := v1.Selection{Before: view, Target: review.Change.Before.Active, Attempt: 2}
					digest, e := change.Digest()
					if e != nil {
						t.Fatal(e)
					}
					next := SelectionReview{change, digest}
					done := make(chan error, 4)
					dial := func(_ context.Context, id string) (net.Conn, PairRun, error) {
						i := 0
						if id != view.Displays[a.run.Review.RemoteDisplay].Device {
							i = 1
						}
						x, y := net.Pipe()
						go func() { done <- dst[i].operations.AcceptSelection(ctx, y, dst[i].run, next) }()
						return x, src[i].run, nil
					}
					vote := make(chan error, 1)
					go func() { vote <- a.operations.SelectWorkspace(ctx, next, dial, false) }()
					select {
					case e := <-sent:
						if e == nil {
							t.Fatal("sent after leave")
						}
						sent <- e
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
					close(unblock)
					if e := <-vote; e != nil {
						t.Fatal("leave", e)
					}
					for range 4 {
						if e := <-done; e != nil {
							t.Fatal(e)
						}
					}
				}
				if mode != "leave" {
					close(unblock)
				}
			}
			if se, re := <-sent, <-received; se == nil || re == nil || ctx.Err() != nil {
				t.Fatal(se, re, ctx.Err())
			}
			if _, e := os.Stat(path); !os.IsNotExist(e) {
				t.Fatal("published", e)
			}
			if mode != "wrong-scope" && mode != "old-mode" {
				_, cp, e := peerupdate.ReviewWorkspaceFile(b.operations.localAppData, a.run.Transfer.ID, false)
				if e != nil || cp.Offset != int64(len(data)) {
					t.Fatal("lost checkpoint", e)
				}
			}
		})
	}
}

func TestWorkspaceJobsParallelAndResume(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	src, dst, review := jobRoster(t, ctx)
	data := bytes.Repeat([]byte("d"), 3<<20)
	paused := make(chan struct{})
	transfer, stop := context.WithCancel(ctx)
	defer stop()
	a, b, path := jobFile(t, src[0], dst[0], data, func(pos int64) {
		if pos == 1<<20 {
			close(paused)
			<-transfer.Done()
		}
	})
	first := startJobPair(transfer, a, b)
	select {
	case <-paused:
	case err := <-first:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if e := a.operations.SelectWorkspace(ctx, review, func(context.Context, string) (net.Conn, PairRun, error) {
		t.Fatal("repeated vote dialled")
		return nil, PairRun{}, v1.ErrDenied
	}, false); e != nil {
		t.Fatal(e)
	}
	// A separate object may finish without taking over the stalled spool.
	x, y := src[1], dst[1]
	msg := []byte("second job")
	sum := sha256.Sum256(msg)
	offer := PairTransfer{Independent: true, ID: v1.SeedID("job", "text"), Format: "text", Size: int64(len(msg)), SHA256: hex.EncodeToString(sum[:])}
	incoming := offer
	offer.Source = bytes.NewReader(msg)
	f, e := os.CreateTemp(t.TempDir(), "text")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	incoming.Staging = f
	published := make(chan struct{}, 1)
	incoming.Publish = func(context.Context) error { published <- struct{}{}; return nil }
	x.run.Sending = true
	x.run.Transfer, y.run.Transfer = &offer, &incoming
	second := startJobPair(ctx, x, y)
	for range 2 {
		if e := <-second; e != nil {
			t.Fatal(e)
		}
	}
	if len(published) != 1 {
		t.Fatal("missing independent text")
	}
	stop()
	for range 2 {
		if e := <-first; e == nil {
			t.Fatal("cancel succeeded")
		}
	}
	_, cp, e := peerupdate.ReviewWorkspaceFile(b.operations.localAppData, b.run.Transfer.ID, false)
	if e != nil || cp.Offset != 1<<20 {
		t.Fatal(cp.Offset, e)
	}
	a.run.Transfer.Source = nil
	a.run.Transfer.File.Restore = true
	b.run.Transfer.File.Restore = true
	b.run.Transfer.Verified = func(pos int64) {
		if pos <= cp.Offset {
			t.Error("checkpoint repeated")
		}
	}
	resumed := startJobPair(ctx, a, b)
	for range 2 {
		if e := <-resumed; e != nil {
			t.Fatal(e)
		}
	}
	if got, e := os.ReadFile(path); e != nil || !bytes.Equal(got, data) {
		t.Fatal("resume", e)
	}
}

func TestWorkspaceRecoveryWaitsForPublication(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	a, b := pairNodes(t, ctx)
	runPair(t, ctx, a, b, "clean")
	s := pairState(t, a)
	data := []byte("publish before recovery")
	hash := sha256.Sum256(data)
	tx := PairTransfer{Independent: true, ID: v1.SeedID("job", "publication"), Format: "file", Size: int64(len(data)), SHA256: hex.EncodeToString(hash[:]), Source: bytes.NewReader(data)}
	rx := tx
	rx.Source = nil
	file, e := os.CreateTemp(t.TempDir(), "stage")
	if e != nil {
		t.Fatal(e)
	}
	defer file.Close()
	rx.Staging = file
	publishing, finish := make(chan struct{}), make(chan struct{})
	rx.Publish = func(ctx context.Context) error {
		close(publishing)
		select {
		case <-finish:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	a.run.Sending, a.run.Transfer, b.run.Transfer = true, &tx, &rx
	jobs := startJobPair(ctx, a, b)
	select {
	case <-publishing:
	case e := <-jobs:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	o := a.operations
	plan := LeaderRecovery{Candidate: s.Document.Local, Target: s.Document.Other()}
	done := make(chan error, 1)
	dialed := make(chan struct{}, 1)
	retry, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		done <- o.RunWorkspaceRecovery(retry, plan, func(ctx context.Context) (net.Conn, PairRun, error) {
			dialed <- struct{}{}
			<-ctx.Done()
			return nil, PairRun{}, ctx.Err()
		})
	}()
	for {
		o.mu.Lock()
		waiting := o.workspaceChanging
		o.mu.Unlock()
		if waiting {
			break
		}
		select {
		case e := <-done:
			t.Fatal("recovery exited during publication", e)
		case <-dialed:
			t.Fatal("early dial")
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	close(finish)
	for range 2 {
		if e := <-jobs; e != nil {
			t.Fatal(e)
		}
	}
	select {
	case <-dialed:
	case e := <-done:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	stop()
	if e := <-done; !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

func TestWorkspaceResumeFileExpiry(t *testing.T) {
	for _, mode := range []string{"waiting", "dialing", "parent-first", "already-expired"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				base := t.TempDir()
				token, err := appsettings.RecoveryToken(base)
				if err != nil {
					t.Fatal(err)
				}
				c := &recoveryCycle{local: "source", candidate: "source", target: "destination", peer: "pin", token: token, ready: func() bool { return true }, available: make(chan struct{}), live: t.Context(), phase: "active"}
				o := &Operations{localAppData: base, recoveryLoop: c}
				if mode != "waiting" {
					close(c.available)
				}
				start := time.Now()
				lifetime, parent := time.Minute, 2*time.Minute
				if mode == "parent-first" {
					parent = time.Second
				}
				if mode == "already-expired" {
					lifetime = 0
				}
				ctx, cancel := context.WithTimeout(t.Context(), parent)
				defer cancel()
				r := PairRun{Review: v1.PairReview{Peer: c.peer}, Transfer: &PairTransfer{Independent: true, File: &peerupdate.WorkspaceFile{Restore: true, Until: start.Add(lifetime)}}}
				dialed := false
				err = o.ResumeWorkspaceFile(ctx, r, func(dial context.Context) (net.Conn, error) {
					dialed = true
					<-dial.Done()
					return nil, dial.Err()
				})
				if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != min(lifetime, parent) || dialed != (mode == "dialing" || mode == "parent-first") {
					t.Fatalf("elapsed=%v dialed=%t error=%v", time.Since(start), dialed, err)
				}
			})
		})
	}
}
