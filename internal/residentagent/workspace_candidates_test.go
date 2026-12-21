//go:build linux || windows

package residentagent

import (
	"context"
	"net"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

type lostCandidateAck struct {
	*pairPort
	conn net.Conn
}

func (p lostCandidateAck) Release(ctx context.Context, k control.PressedToken) error {
	err := p.pairPort.Release(ctx, k)
	if k.Code == 30 {
		p.conn.Close()
	}
	return err
}

func TestCandidateHandoff(t *testing.T) {
	for _, mode := range []string{"cold", "warm", "contexts", "send-context", "receive-context", "cancel", "expiry", "suspend", "slow", "revision", "limit", "lost-release"} {
		t.Run(mode, func(t *testing.T) { measureCandidate(t, mode) })
	}
}

// The measured interval excludes setup and starts at the crossing event.
// This loopback rehearsal cannot satisfy the physical Wi-Fi release gate.
func TestCandidateLatency(t *testing.T) {
	var timings [2][]time.Duration
	for i := range 20 {
		for j := range 2 {
			k := (i + j) % 2
			mode := []string{"cold", "warm"}[k]
			if !t.Run(mode, func(t *testing.T) {
				timings[k] = append(timings[k], measureCandidate(t, mode))
			}) {
				return
			}
		}
	}
	for k, x := range timings {
		if len(x) != 20 {
			return
		}
		slices.Sort(x)
		t.Logf("%s n=%d p50=%v p95=%v", []string{"cold", "warm"}[k], len(x), x[9], x[18])
	}
}

func measureCandidate(t *testing.T, mode string) time.Duration {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	src, dst := handoffPeers(t, ctx, true)
	runPair(t, ctx, src[0], dst[0], "clean")
	doc := pairState(t, src[0]).Document.Clone()
	a, b := doc.Local, doc.Other()
	space := doc.Spaces[doc.Active]
	ab := v1.SeedID("route", doc.Active+a)
	ids := []string{b, "", ""}
	routes := []string{ab, "", ""}
	for i := 1; i < 3; i++ {
		cert, e := dst[i].pairing.identities.OpenTransport(transport.AuthenticatedPeerConnector, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		key, e := transport.ProductKeyFingerprint(cert.Leaf)
		if e != nil {
			t.Fatal(e)
		}
		id := v1.SeedID("role", key)
		ids[i] = id
		doc.Devices[id] = v1.Device{Key: src[i].run.Review.Peer, Generation: 1}
		display := src[i].run.Review.RemoteDisplay
		doc.Displays[display] = v1.Display{Device: id, Confirmed: true}
		space.Members[id] = ""
		space.Grants = append(space.Grants, v1.Grant{Source: a, Target: id, Input: true, Revision: 1})
		route := space.Routes[ab]
		route.From.Display = src[0].run.Review.RemoteDisplay
		route.To.Display = display
		route.From.Span = []control.EdgeSpan{{}, {Start: 2, End: 49}, {Start: 50, End: 98}}[i]
		routes[i] = v1.SeedID("route", b+id)
		space.Routes[routes[i]] = route
	}
	doc.Spaces[doc.Active] = space
	digest, e := doc.HandoffDigest()
	if e != nil {
		t.Fatal(e)
	}
	events := make(chan HandoffEvent, 8)
	ready := make(chan string, 4)
	result := make(chan error, 1)
	var calls, entered [3]atomic.Int32
	var ports [3]*pairPort
	var finished [3]chan error
	for i := range 3 {
		ports[i] = &pairPort{make(chan uint32, 4), make(chan uint32, 4)}
		finished[i] = make(chan error, 3)
	}
	sendContext := mode == "contexts" || mode == "send-context"
	receiveContext := mode == "contexts" || mode == "receive-context"
	open := func(i int) net.Conn {
		calls[i].Add(1)
		left, right := net.Pipe()
		n := dst[i]
		n.run.Port = ports[i]
		if i == 0 && mode == "lost-release" {
			n.run.Port = lostCandidateAck{ports[i], right}
		}
		plan := doc.Clone()
		plan.Local = ids[i]
		n.run.Handoff = &HandoffRun{prepareCodec: codecExperiment(receiveContext), Plan: plan, Source: a, Route: routes[i], Approved: digest, Check: ctx.Err, Enter: func(context.Context, v1.Port, control.EdgeHeight) error { entered[i].Add(1); return nil }}
		go func() { finished[i] <- n.operations.RunWorkspacePair(ctx, right, n.run) }()
		return left
	}
	var outdated, delayed atomic.Bool
	check := func() error {
		if outdated.Load() {
			return v1.ErrStale
		}
		return ctx.Err()
	}
	tx := src[0]
	tx.run.Sending = true
	tx.run.Handoff = &HandoffRun{prepareCodec: codecExperiment(sendContext), Plan: doc, Source: a, Route: ab, Approved: digest, Height: 32768, Check: check, Events: events, PrepareCandidates: mode != "cold", Prepared: ready, Dial: func(dialCtx context.Context, id string) (net.Conn, v1.PairReview, error) {
		i := slices.Index(ids, id)
		if i < 1 {
			return nil, v1.PairReview{}, v1.ErrDenied
		}
		if mode == "slow" && i == 1 && delayed.CompareAndSwap(false, true) {
			<-dialCtx.Done()
			return nil, v1.PairReview{}, dialCtx.Err()
		}
		return open(i), src[i].run.Review, nil
	}}
	go func() { result <- tx.operations.RunWorkspacePair(ctx, open(0), tx.run) }()
	key := func(k uint32) {
		events <- HandoffEvent{Action: control.InputAction{Kind: control.InputKeyDown, Code: k}}
	}
	waitKey := func(i int, k uint32) {
		select {
		case got := <-ports[i].down:
			if got != k {
				t.Fatal(got)
			}
		case err := <-result:
			t.Fatal("sender", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	key(30)
	waitKey(0, 30)
	if mode == "limit" {
		events <- HandoffEvent{Candidates: routes}
	} else {
		events <- HandoffEvent{Candidates: routes[1:]}
	}
	if mode != "cold" && mode != "limit" {
		seen := map[string]bool{}
		want := 2
		if mode == "slow" {
			want = 1
		}
		for len(seen) < want {
			select {
			case id := <-ready:
				seen[id] = true
			case err := <-result:
				t.Fatal(err)
			case <-ctx.Done():
				t.Fatal("candidate not ready", seen)
			}
		}
	}
	key(31)
	waitKey(0, 31)
	if entered[1].Load()+entered[2].Load() != 0 {
		t.Fatal("early activation")
	}
	awaitDiscard := func(i int) {
		select {
		case err := <-finished[i]:
			if err == nil {
				t.Fatal("unselected session succeeded")
			}
		case <-ctx.Done():
			t.Fatal("candidate leaked")
		}
		if entered[i].Load() != 0 || len(ports[i].down) != 0 || pairState(t, dst[i]).Stage != 0 {
			t.Fatal("speculative input or durable change")
		}
	}
	switch mode {
	case "revision", "lost-release":
		outdated.Store(mode == "revision")
		events <- HandoffEvent{Route: routes[1], Height: 16384}
		if <-result == nil {
			t.Fatal("unsafe handoff", mode)
		}
		<-finished[0]
		if mode == "lost-release" && !pairState(t, src[0]).Outstanding {
			t.Fatal("release fence lost")
		}
		awaitDiscard(1)
		awaitDiscard(2)
		return 0
	case "suspend":
		cancel()
		if <-result == nil {
			t.Fatal("cancelled session succeeded")
		}
		for i := range 3 {
			<-finished[i]
		}
		if entered[1].Load()+entered[2].Load() != 0 {
			t.Fatal("entered after cancellation")
		}
		return 0
	case "cancel", "expiry":
		if mode == "cancel" {
			events <- HandoffEvent{Candidates: []string{}}
		}
		awaitDiscard(1)
		awaitDiscard(2)
	}
	start := time.Now()
	events <- HandoffEvent{Route: routes[1], Height: 16384}
	key(32)
	waitKey(1, 32)
	elapsed := time.Since(start)
	close(events)
	if e := <-result; e != nil {
		t.Fatal(e)
	}
	for i := range 2 {
		if e := <-finished[i]; e != nil {
			t.Fatal(e)
		}
	}
	if mode == "warm" || sendContext || receiveContext || mode == "slow" {
		awaitDiscard(2)
	}
	expected := int32(1)
	if mode == "cancel" || mode == "expiry" {
		expected++
	}
	if calls[1].Load() != expected || entered[1].Load() != 1 || len(ports[1].up) != 1 || entered[2].Load() != 0 || (mode == "cold" || mode == "limit") && calls[2].Load() != 0 {
		t.Fatal("unexpected dial, release or entry")
	}
	return elapsed
}

// A higher floor or expired reservation can replace a speculative binding.
// Rebuild before sending prepare, never after a failed commit match.
func codecExperiment(enabled bool) codecPreparation {
	if !enabled {
		return nil
	}
	return func(b v1.Binding, peer transport.AuthenticatedPeerContext, cached *transport.PreparedInput) (*transport.PreparedInput, error) {
		if cached.Matches(b, peer) {
			return cached, nil
		}
		return transport.PrepareInput(b, peer)
	}
}
