//go:build linux || windows

package residentagent

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/agentlifecycle"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peerupdate"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func saveResumeVote(t *testing.T, n pairNode, v appsettings.LeaderVote) {
	t.Helper()
	j, e := appsettings.OpenPairJournal(n.operations.localAppData)
	if e != nil {
		t.Fatal(e)
	}
	v.Term = j.State().Floor + 1
	if e := errors.Join(j.VoteLeader(v), j.Close()); e != nil {
		t.Fatal(e)
	}
}

func TestWorkspaceResumeAllMembers(t *testing.T) {
	runWorkspaceResume(t, false)
}

func TestWorkspaceResumeLeaseLostBeforePublish(t *testing.T) {
	runWorkspaceResume(t, true)
}

func runWorkspaceResume(t *testing.T, interrupt bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	src, dst, _ := votedRoster(t, ctx, true)
	a, b, w := src[1], dst[1], dst[0]
	view, scope, e := pairState(t, a).LeaderView()
	if e != nil {
		t.Fatal(e)
	}
	target := view.Displays[a.run.Review.RemoteDisplay].Device
	witness := view.Displays[src[0].run.Review.RemoteDisplay].Device
	data := bytes.Repeat([]byte("f"), 2<<20)
	paused := make(chan struct{})
	transfer, stop := context.WithCancel(ctx)
	defer stop()
	tx, rx, path := jobFile(t, a, b, data, func(offset int64) {
		if offset == 1<<20 {
			close(paused)
			<-transfer.Done()
		}
	})
	jobs := startJobPair(transfer, tx, rx)
	select {
	case <-paused:
	case e := <-jobs:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	stop()
	for range 2 {
		if e := <-jobs; e == nil {
			t.Fatal("unexpected publication")
		}
	}
	tx.run.Transfer.Source = nil
	tx.run.Transfer.File.Restore = true
	rx.run.Transfer.File.Restore = true
	rx.run.Transfer.Verified = func(offset int64) {
		if offset <= 1<<20 {
			t.Error("verified bytes repeated")
		}
	}
	for _, n := range []pairNode{a, b, w} {
		saveResumeVote(t, n, appsettings.LeaderVote{Scope: scope, Candidate: view.Local, Target: target})
	}
	var permission, online atomic.Bool
	done := make(chan error, 3)
	incoming := []chan net.Conn{make(chan net.Conn), make(chan net.Conn)}
	port := &pairPort{make(chan uint32, 4), make(chan uint32, 4)}
	spare := &pairPort{make(chan uint32, 4), make(chan uint32, 4)}
	for i, n := range dst {
		n.run.Port = spare
		if i == 1 {
			n.run.Port = port
		}
		go func() {
			done <- n.operations.ResumeWorkspace(ctx, WorkspaceResume{Ready: func() bool { return true }, Open: func(ctx context.Context, id string) (net.Conn, PairRun, error) {
				if id != view.Local {
					return nil, PairRun{}, v1.ErrDenied
				}
				select {
				case raw := <-incoming[i]:
					return raw, n.run, nil
				case <-ctx.Done():
					return nil, PairRun{}, ctx.Err()
				}
			}})
		}()
	}
	gate := agentlifecycle.NewInputGate()
	a.operations.inputGate = gate
	queues := make(chan chan control.InputAction, 16)
	go func() {
		done <- a.operations.ResumeWorkspace(ctx, WorkspaceResume{Ready: permission.Load, Open: func(ctx context.Context, id string) (net.Conn, PairRun, error) {
			i := 1
			if id == witness {
				if !online.Load() {
					return nil, PairRun{}, errors.New("offline")
				}
				i = 0
			} else if id != target {
				return nil, PairRun{}, v1.ErrDenied
			}
			l, r := net.Pipe()
			select {
			case incoming[i] <- r:
			case <-ctx.Done():
				l.Close()
				r.Close()
				return nil, PairRun{}, ctx.Err()
			}
			run := src[i].run
			if i == 1 {
				run.Sending = true
				q := make(chan control.InputAction, 3)
				run.Actions = q
				if online.Load() {
					queues <- q
				}
			}
			return l, run, nil
		}})
	}()
	wait := func(phase string) {
		t.Helper()
		for {
			rd := a.operations.Readiness(ctx, src[0].run.Review.Peer)
			if rd.Recovery == phase && (phase != "network" || rd.Missing) {
				return
			}
			select {
			case e := <-done:
				t.Fatal("early exit", e)
			case <-ctx.Done():
				t.Fatal("expected", phase, rd)
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	wait("permission")
	permission.Store(true)
	wait("locked")
	gate.SetReady(true)
	wait("network")
	snapshot := func() appsettings.PairState {
		state, e := appsettings.ReadPairState(a.operations.localAppData)
		if e != nil {
			t.Fatal(e)
		}
		return state
	}
	if snapshot().Outstanding || len(port.down) != 0 {
		t.Fatal("partial roster admitted input")
	}
	blocked := startJobPair(ctx, tx, rx)
	for range 2 {
		if e := <-blocked; e == nil {
			t.Fatal("resumed before lease")
		}
	}
	online.Store(true)
	press := func(code uint32) chan control.InputAction {
		t.Helper()
		wait("active")
		var q chan control.InputAction
		select {
		case q = <-queues:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		q <- control.InputAction{Kind: control.InputKeyDown, Code: code}
		select {
		case k := <-port.down:
			if k != code {
				t.Fatal(k)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return q
	}
	old := press(30)
	// This participant can only vote. No lease can wake a file waiter here.
	witnessRun := w.run
	witnessRun.Transfer = rx.run.Transfer
	bounded, stopWait := context.WithTimeout(ctx, time.Second)
	err := w.operations.ResumeWorkspaceFile(bounded, witnessRun, func(context.Context) (net.Conn, error) {
		t.Error("witness opened a file socket")
		return nil, v1.ErrDenied
	})
	stopWait()
	if !errors.Is(err, v1.ErrDenied) {
		t.Fatalf("witness restore: %v", err)
	}
	prior := snapshot()
	var interrupted <-chan error
	var unblock chan struct{}
	if interrupt {
		verified := make(chan struct{})
		unblock = make(chan struct{})
		// Hold the receiver after its final durable checkpoint, before it
		// can request permission to publish. Keep both caller contexts live.
		receiving := rx.run
		transfer := *receiving.Transfer
		receiving.Transfer = &transfer
		transfer.Verified = func(offset int64) {
			if offset != int64(len(data)) {
				t.Errorf("unexpected checkpoint %d", offset)
				return
			}
			close(verified)
			select {
			case <-unblock:
			case <-ctx.Done():
			}
		}
		l, r := net.Pipe()
		defer l.Close()
		defer r.Close()
		results := make(chan error, 2)
		interrupted = results
		go func() {
			results <- a.operations.ResumeWorkspaceFile(ctx, tx.run, func(context.Context) (net.Conn, error) { return l, nil })
		}()
		go func() {
			results <- b.operations.ResumeWorkspaceFile(ctx, receiving, func(context.Context) (net.Conn, error) { return r, nil })
		}()
		select {
		case <-verified:
		case err := <-results:
			t.Fatal("early restore exit", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	permission.Store(false)
	select {
	case k := <-port.up:
		if k != 30 {
			t.Fatal(k)
		}
	case <-ctx.Done():
		t.Fatal("key stuck")
	}
	wait("permission")
	if interrupt {
		close(unblock)
		for range 2 {
			select {
			case err := <-interrupted:
				if err == nil || ctx.Err() != nil {
					t.Fatal("lost lease must stop restore", err, ctx.Err())
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("published under retired lease", err)
		}
		offer, cp, err := peerupdate.ReviewWorkspaceFile(b.operations.localAppData, rx.run.Transfer.ID, false)
		if err != nil || cp.Offset != int64(len(data)) || offer.SHA256 != tx.run.Transfer.SHA256 {
			t.Fatal("checkpoint lost", cp.Offset, err)
		}
		rx.run.Transfer.Verified = func(int64) { t.Error("completed checkpoint retransmitted") }
	}
	files := make(chan error, 2)
	wires := make(chan net.Conn)
	go func() {
		files <- a.operations.ResumeWorkspaceFile(ctx, tx.run, func(ctx context.Context) (net.Conn, error) {
			l, r := net.Pipe()
			select {
			case wires <- r:
				return l, nil
			case <-ctx.Done():
				l.Close()
				r.Close()
				return nil, ctx.Err()
			}
		})
	}()
	go func() {
		files <- b.operations.ResumeWorkspaceFile(ctx, rx.run, func(ctx context.Context) (net.Conn, error) {
			select {
			case raw := <-wires:
				return raw, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
	}()
	old <- control.InputAction{Kind: control.InputKeyDown, Code: 31}
	permission.Store(true)
	fresh := press(32)
	if snapshot().Leader.Term <= prior.Floor || len(spare.down) != 0 {
		t.Fatal("invalid ownership")
	}
	jobs = files
	for range 2 {
		if e := <-jobs; e != nil {
			t.Fatal("restore", e)
		}
	}
	if got, e := os.ReadFile(path); e != nil || !bytes.Equal(got, data) {
		t.Fatal("file mismatch", e)
	}
	close(fresh)
	for range 3 {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	if len(port.up) != 1 || <-port.up != 32 || pairState(t, b).Outstanding {
		t.Fatal("missing release")
	}
}

func TestWorkspaceResumeManualStop(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	src, dst, _ := jobRoster(t, ctx)
	a := src[0]
	view, scope, e := pairState(t, a).LeaderView()
	if e != nil {
		t.Fatal(e)
	}
	dialed := make(chan struct{}, 1)
	p := WorkspaceResume{Ready: func() bool { return true }, Open: func(ctx context.Context, _ string) (net.Conn, PairRun, error) {
		dialed <- struct{}{}
		<-ctx.Done()
		return nil, PairRun{}, ctx.Err()
	}}
	if e := a.operations.ResumeWorkspace(ctx, p); !errors.Is(e, v1.ErrDenied) || len(dialed) != 0 {
		t.Fatal("no saved decision", e)
	}
	saveResumeVote(t, a, appsettings.LeaderVote{Scope: scope, Candidate: view.Local, Target: pairState(t, dst[0]).Document.Local})
	done := make(chan error, 1)
	go func() { done <- a.operations.ResumeWorkspace(ctx, p) }()
	select {
	case <-dialed:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, e := a.operations.disconnect(ctx, true); e != nil {
		t.Fatal(e)
	}
	if e := <-done; !errors.Is(e, context.Canceled) || ctx.Err() != nil {
		t.Fatal(e)
	}
	if e := a.operations.ResumeWorkspace(ctx, p); !errors.Is(e, v1.ErrDenied) || len(dialed) != 0 {
		t.Fatal(e)
	}
}

func TestWorkspaceResumeOptOutDuringDial(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	src, dst := handoffNodes(t, ctx)
	a, b := src[0], dst[0]
	runPair(t, ctx, a, b, "clean")
	s := pairState(t, a)
	saveResumeVote(t, a, appsettings.LeaderVote{Scope: s.Digest, Candidate: s.Document.Local, Target: s.Document.Other()})
	floor := pairState(t, a).Floor
	opened := 0
	err := a.operations.ResumeWorkspace(ctx, WorkspaceResume{Ready: func() bool { return true }, Open: func(_ context.Context, id string) (net.Conn, PairRun, error) {
		opened++
		if opened != 1 || id != s.Document.Other() {
			t.Fatal("unexpected redial")
		}
		j, e := appsettings.OpenPairJournal(a.operations.localAppData)
		if e != nil {
			t.Fatal(e)
		}
		if e := errors.Join(j.DisableLeaderRecovery(), j.Close()); e != nil {
			t.Fatal(e)
		}
		l, r := net.Pipe()
		defer r.Close()
		run := a.run
		run.Actions = make(chan control.InputAction)
		run.Sending = true
		return l, run, nil
	}})
	after := pairState(t, a)
	if !errors.Is(err, v1.ErrStale) || opened != 1 || after.Leader != nil || after.Floor != floor {
		t.Fatal(err, opened, after.Floor)
	}
}

func TestWorkspaceResumePauseAndRearmDuringDial(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	src, dst := handoffNodes(t, ctx)
	a := src[0]
	runPair(t, ctx, a, dst[0], "clean")
	s := pairState(t, a)
	target := s.Document.Other()
	saveResumeVote(t, a, appsettings.LeaderVote{Scope: s.Digest, Candidate: s.Document.Local, Target: target})
	before := pairState(t, a)
	base := a.operations.localAppData
	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	deadline, _ := ctx.Deadline()
	if err := remote.SetReadDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	read := make(chan error, 1)
	go func() {
		_, err := remote.Read(make([]byte, 1))
		read <- err
	}()

	opened := 0
	p := WorkspaceResume{Ready: func() bool { return true }}
	p.Open = func(_ context.Context, id string) (net.Conn, PairRun, error) {
		opened++
		if opened != 1 || id != target {
			t.Fatal("unexpected stale dial", opened, id)
		}
		for _, paused := range []bool{true, false} {
			if err := appsettings.PauseRecovery(base, paused); err != nil {
				t.Fatal(err)
			}
		}
		run := a.run
		run.Sending = true
		run.Actions = make(chan control.InputAction)
		return local, run, nil
	}
	err := a.operations.ResumeWorkspace(ctx, p)
	if !errors.Is(err, v1.ErrDenied) || opened != 1 || ctx.Err() != nil {
		t.Fatal("superseded recovery", err, opened, ctx.Err())
	}
	if err := <-read; err != io.EOF {
		t.Fatal("stale connection must close before handshake", err)
	}
	after := pairState(t, a)
	if after.Leader == nil || *after.Leader != *before.Leader || after.Floor != before.Floor || after.Outstanding {
		t.Fatal("stale recovery changed the saved decision")
	}

	// A new supervisor can still dial the saved peer. Stop at that boundary.
	fresh, stop := context.WithCancel(ctx)
	defer stop()
	p.Open = func(_ context.Context, id string) (net.Conn, PairRun, error) {
		opened++
		if id != target {
			t.Fatal("wrong peer after rearm", id)
		}
		stop()
		return nil, PairRun{}, context.Canceled
	}
	if err := a.operations.ResumeWorkspace(fresh, p); !errors.Is(err, context.Canceled) || opened != 2 || ctx.Err() != nil {
		t.Fatal("fresh recovery did not dial once", err, opened, ctx.Err())
	}
}
