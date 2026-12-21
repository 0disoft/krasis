//go:build linux || windows

package residentagent

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func TestWorkspaceRecoverySuccessor(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	src, dst := handoffNodes(t, ctx)
	a, b := src[0], dst[0]
	runPair(t, ctx, a, b, "drop")
	old := pairState(t, a)
	if !old.Sending || !old.Outstanding {
		t.Fatal("lost sender was not fenced")
	}
	plan := LeaderRecovery{Candidate: old.Document.Other(), Target: old.Document.Local}
	a.run.Scope, b.run.Scope = old.Digest, old.Digest
	a.run.Recovery, b.run.Recovery = &plan, &plan
	runPair(t, ctx, b, a, "clean")
	for _, node := range []pairNode{a, b} {
		state := pairState(t, node)
		if state.Leader == nil || state.Leader.Candidate != plan.Candidate || state.Leader.Term <= old.Floor || state.Floor != state.Leader.Term+1 || state.Outstanding {
			t.Fatal("vote not retained")
		}
		j, e := appsettings.OpenPairJournal(node.operations.localAppData)
		if e != nil {
			t.Fatal(e)
		}
		conflict := *state.Leader
		conflict.Candidate, conflict.Target = conflict.Target, conflict.Candidate
		if e = j.VoteLeader(conflict); !errors.Is(e, v1.ErrStale) {
			t.Fatal("competing leader", e)
		}
		conflict.Term = old.Floor
		if e = j.VoteLeader(conflict); !errors.Is(e, v1.ErrStale) {
			t.Fatal("old term", e)
		}
		if e = j.Close(); e != nil {
			t.Fatal(e)
		}
	}
	runPair(t, ctx, src[0], dst[0], "reject")
	for _, node := range []pairNode{a, b} {
		prior := pairState(t, node)
		j, e := appsettings.OpenPairJournal(node.operations.localAppData)
		if e != nil {
			t.Fatal(e)
		}
		if e = j.DisableLeaderRecovery(); e != nil {
			t.Fatal(e)
		}
		if e = j.Close(); e != nil {
			t.Fatal(e)
		}
		if s := pairState(t, node); s.Leader != nil || s.Floor != prior.Floor {
			t.Fatal("rollback lost floor")
		}
	}
	runPair(t, ctx, src[0], dst[0], "clean")
}

func TestWorkspaceRecoveryAutomatic(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	src, dst := handoffNodes(t, ctx)
	a, b := src[0], dst[0]
	runPair(t, ctx, a, b, "clean")
	state := pairState(t, a)
	plan := LeaderRecovery{Candidate: state.Document.Local, Target: state.Document.Other()}
	a.run.Scope, b.run.Scope = state.Digest, state.Digest
	a.run.Sending = true
	port := &pairPort{make(chan uint32, 4), make(chan uint32, 4)}
	b.run.Port = port
	type attempt struct {
		conn    net.Conn
		actions chan control.InputAction
	}
	attempts := make(chan attempt, 2)
	results := make(chan error, 2)
	offline := make(chan struct{})
	reconnect := make(chan struct{})
	receivers := make(chan net.Conn)
	go func() {
		results <- b.operations.RunWorkspaceRecovery(ctx, plan, func(ctx context.Context) (net.Conn, PairRun, error) {
			select {
			case c := <-receivers:
				return c, b.run, nil
			case <-ctx.Done():
				return nil, PairRun{}, ctx.Err()
			}
		})
	}()
	go func() {
		n := 0
		results <- a.operations.RunWorkspaceRecovery(ctx, plan, func(ctx context.Context) (net.Conn, PairRun, error) {
			n++
			if n == 2 {
				close(offline)
				return nil, PairRun{}, errors.New("partition")
			}
			if n > 2 {
				select {
				case <-reconnect:
				case <-ctx.Done():
					return nil, PairRun{}, ctx.Err()
				}
			}
			l, r := net.Pipe()
			select {
			case receivers <- r:
			case <-ctx.Done():
				l.Close()
				r.Close()
				return nil, PairRun{}, ctx.Err()
			}
			run := a.run
			actions := make(chan control.InputAction, 2)
			run.Actions = actions
			attempts <- attempt{l, actions}
			return l, run, nil
		})
	}()
	wait := func(ch chan uint32, want uint32) {
		t.Helper()
		select {
		case n := <-ch:
			if n != want {
				t.Fatal(n)
			}
		case err := <-results:
			t.Fatal("early exit", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	start := func(key uint32) attempt {
		t.Helper()
		select {
		case p := <-attempts:
			p.actions <- control.InputAction{Kind: control.InputKeyDown, Code: key}
			wait(port.down, key)
			return p
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return attempt{}
	}
	first := start(30)
	first.conn.Close()
	wait(port.up, 30)
	select {
	case <-offline:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	first.actions <- control.InputAction{Kind: control.InputKeyDown, Code: 31}
	prior := pairState(t, a)
	select {
	case <-time.After(v1.LeaseTTL + 100*time.Millisecond):
	case <-port.down:
		t.Fatal("partition admitted input")
	case <-results:
		t.Fatal("retry stopped")
	}
	if prior.Leader == nil || pairState(t, a).Floor != prior.Floor {
		t.Fatal("expiry elected a leader")
	}
	close(reconnect)
	second := start(32)
	close(second.actions)
	wait(port.up, 32)
	for range 2 {
		if e := <-results; e != nil {
			t.Fatal(e)
		}
	}
	for _, node := range []pairNode{a, b} {
		s := pairState(t, node)
		if s.Leader == nil || s.Leader.Term <= prior.Floor || s.Outstanding {
			t.Fatal("no fresh lease")
		}
	}
}

func TestWorkspaceRecoveryAllMembers(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	src, dst, review := selectionFixture(t, ctx)
	d := review.Change.Before
	ab, abc := d.Spaces[d.Active], d.Spaces[review.Change.Target]
	b := d.Displays[src[0].run.Review.RemoteDisplay].Device
	c := d.Displays[src[1].run.Review.RemoteDisplay].Device
	abc.Members[b] = ""
	abc.Grants = append(abc.Grants, ab.Grants...)
	for key, route := range ab.Routes {
		route.From.Edge = route.From.Edge.Opposite()
		route.To.Edge = route.To.Edge.Opposite()
		abc.Routes[key] = route
	}
	d.Spaces[review.Change.Target] = abc
	var err error
	review.Approved, err = review.Change.Digest()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 4)
	dial := func(_ context.Context, id string) (net.Conn, PairRun, error) {
		i := 0
		if id == c {
			i = 1
		}
		l, r := net.Pipe()
		go func() { done <- dst[i].operations.AcceptSelection(ctx, r, dst[i].run, review) }()
		return l, src[i].run, nil
	}
	if err = src[0].operations.SelectWorkspace(ctx, review, dial, false); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if err = <-done; err != nil {
			t.Fatal(err)
		}
	}
	view, scope, err := pairState(t, src[0]).LeaderView()
	if err != nil {
		t.Fatal(err)
	}
	plan := LeaderRecovery{Candidate: view.Local, Target: c}
	tx, rx := src[1], dst[1]
	tx.run.Scope, rx.run.Scope = scope, scope
	tx.run.Recovery, rx.run.Recovery = &plan, &plan
	runPair(t, ctx, tx, rx, "reject")
	if pairState(t, tx).Leader != nil {
		t.Fatal("election without B")
	}
	witness := dst[0].run
	witness.Scope = scope
	witness.Recovery = &plan
	port := &pairPort{make(chan uint32, 2), make(chan uint32, 2)}
	witness.Port = port
	wires := make(chan net.Conn, 2)
	plan.Witness = func(_ context.Context, id string) (net.Conn, PairRun, error) {
		if id != b {
			return nil, PairRun{}, v1.ErrDenied
		}
		l, r := net.Pipe()
		wires <- l
		go func() { done <- dst[0].operations.RunWorkspacePair(ctx, r, witness) }()
		return l, src[0].run, nil
	}
	runPair(t, ctx, tx, rx, "clean")
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	elected := pairState(t, tx).Leader
	if elected == nil || len(port.down) != 0 {
		t.Fatal("witness received input or vote missing")
	}
	for _, node := range dst {
		s := pairState(t, node)
		if s.Leader == nil || *s.Leader != *elected {
			t.Fatal("different decisions")
		}
	}
	<-wires
	// Removing a passive member while the target holds a key must stop
	// renewals and release that key before a subsequent agreement.
	l, r := net.Pipe()
	actions := make(chan control.InputAction, 1)
	actions <- control.InputAction{Kind: control.InputKeyDown, Code: 32}
	tx.run.Sending, tx.run.Actions = true, actions
	targetPort := &pairPort{make(chan uint32, 2), make(chan uint32, 2)}
	rx.run.Port = targetPort
	go func() { done <- tx.operations.RunWorkspacePair(ctx, l, tx.run) }()
	go func() { done <- rx.operations.RunWorkspacePair(ctx, r, rx.run) }()
	select {
	case key := <-targetPort.down:
		if key != 32 {
			t.Fatal(key)
		}
	case e := <-done:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	(<-wires).Close()
	select {
	case key := <-targetPort.up:
		if key != 32 {
			t.Fatal(key)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for range 3 {
		if err = <-done; err == nil {
			t.Fatal("partition reported as normal release")
		}
	}
	if pairState(t, rx).Outstanding || ctx.Err() != nil {
		t.Fatal("receiver did not release")
	}
	runPair(t, ctx, tx, rx, "clean")
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if pairState(t, tx).Leader.Term <= elected.Term {
		t.Fatal("reused old election")
	}
}

func TestWorkspaceRecoveryRefusesStaleAndUnreleased(t *testing.T) {
	start := time.Now()
	for _, delta := range []time.Duration{-time.Second, v1.LeaseTTL, 10 * time.Minute} {
		if recoveryFresh(start, start.Add(delta)) {
			t.Fatal("accepted expired interval", delta)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	src, dst := handoffNodes(t, ctx)
	a, b := src[0], dst[0]
	runPair(t, ctx, a, b, "clean")
	old := pairState(t, a)
	plan := LeaderRecovery{Candidate: old.Document.Local, Target: old.Document.Other()}
	a.run.Scope, b.run.Scope = old.Digest, old.Digest
	a.run.Recovery, b.run.Recovery = &plan, &plan
	conflict := LeaderRecovery{Candidate: plan.Target, Target: plan.Candidate}
	b.run.Recovery = &conflict
	runPair(t, ctx, a, b, "reject")
	b.run.Recovery = &plan
	b.run.Scope = v1.SeedID("wrong", old.Digest)
	runPair(t, ctx, a, b, "reject")
	b.run.Scope = old.Digest
	j, err := appsettings.OpenPairJournal(b.operations.localAppData)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.Reserve(old.Floor+1, false); err != nil {
		t.Fatal(err)
	}
	if err = j.Close(); err != nil {
		t.Fatal(err)
	}
	runPair(t, ctx, a, b, "reject")
	if s := pairState(t, b); !s.Outstanding || s.Leader != nil || pairState(t, a).Leader != nil {
		t.Fatal("uncertain receiver voted")
	}
}

// Hold the authenticated reply after the participant has written its vote.
// No assumptions about TLS packet numbering or framing are needed.
type delayedLeaderVote struct {
	net.Conn
	base    string
	delayed bool
}

func (c *delayedLeaderVote) Write(p []byte) (int, error) {
	if !c.delayed {
		s, e := appsettings.ReadPairState(c.base)
		if e != nil {
			return 0, e
		}
		if s.Leader != nil {
			c.delayed = true
			time.Sleep(v1.LeaseTTL + 100*time.Millisecond)
		}
	}
	return c.Conn.Write(p)
}

func TestWorkspaceRecoveryDelayedVote(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	src, dst := handoffNodes(t, ctx)
	a, b := src[0], dst[0]
	runPair(t, ctx, a, b, "clean")
	prior := pairState(t, a)
	plan := LeaderRecovery{Candidate: prior.Document.Local, Target: prior.Document.Other()}
	a.run.Recovery, b.run.Recovery = &plan, &plan
	a.run.Scope, b.run.Scope = prior.Digest, prior.Digest
	port := &pairPort{make(chan uint32, 2), make(chan uint32, 2)}
	b.run.Port = port
	actions := make(chan control.InputAction, 1)
	actions <- control.InputAction{Kind: control.InputKeyDown, Code: 30}
	close(actions)
	a.run.Sending, a.run.Actions = true, actions
	l, r := net.Pipe()
	delayed := &delayedLeaderVote{Conn: r, base: b.operations.localAppData}
	done := make(chan error, 2)
	go func() { done <- a.operations.RunWorkspacePair(ctx, l, a.run) }()
	go func() { done <- b.operations.RunWorkspacePair(ctx, delayed, b.run) }()
	for range 2 {
		if err := <-done; err == nil {
			t.Fatal("late vote accepted")
		}
	}
	if !delayed.delayed || ctx.Err() != nil || len(port.down) != 0 {
		t.Fatal("late response must fence input")
	}
	partial := pairState(t, b)
	if partial.Leader == nil || partial.Outstanding {
		t.Fatal("missing durable vote")
	}
	runPair(t, ctx, a, b, "clean")
	if pairState(t, a).Leader.Term <= partial.Floor {
		t.Fatal("late vote reused")
	}
}
