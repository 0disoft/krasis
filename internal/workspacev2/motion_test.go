package workspacev2

import (
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	"testing"
)

func TestMotionExchangeEvidence(t *testing.T) {
	id := func(s string) string { return v1.SeedID("joint", s) }
	a := Allocation{Port: 10020, Groups: []Group{{id("a"), id("1"), id("2"), 3, 1, false}, {id("b"), id("3"), id("4"), 4, 1, false}}}
	x, err := a.ExchangeFor(Command{id("a"), 4, 1, id("swap")})
	if err != nil {
		t.Fatal(err)
	}
	var pairs [2]MotionPair
	for i, g := range a.Groups {
		pairs[i] = MotionPair{{g.Source, g.Generation, 10, []MotionRun{{2, true}}}, {g.Target, g.Generation, 4, []MotionRun{{3, true}, {5, false}, {7, true}}}}
	}
	digest, ok := x.MotionDigest(pairs)
	if !ok {
		t.Fatal("pending tails")
	}
	bad := pairs
	bad[0][0].Sent = 6
	if _, ok = x.MotionDigest(bad); ok {
		t.Fatal("over-claimed application")
	}
	bad[0][0].Sent = 9
	if d, ok := x.MotionDigest(bad); !ok || d == digest {
		t.Fatal("canceled suffix not bound")
	}
	bad[0][0] = pairs[1][0]
	if _, ok = x.MotionDigest(bad); ok {
		t.Fatal("substituted release")
	}
	bad = pairs
	bad[0][1].Generation++
	if _, ok = x.MotionDigest(bad); ok {
		t.Fatal("wrong generation")
	}
	bad = pairs
	bad[1][1].Received = []MotionRun{{4, true}, {2, false}}
	if _, ok = x.MotionDigest(bad); ok {
		t.Fatal("overlap")
	}
	l := Ledger{Groups: x.Before, Swap: &x}
	votes := map[string]Vote{}
	for _, pair := range pairs {
		for _, e := range pair {
			votes[e.Device] = Vote{x.DecisionDigest(digest), "released", true}
		}
	}
	if _, err = l.RecoverWithMotion(x.ID, "released", 5, 1, votes, digest); err != nil {
		t.Fatal(err)
	}
	votes[pairs[1][1].Device] = Vote{x.Digest(), "released", true}
	if _, err = l.RecoverWithMotion(x.ID, "released", 5, 1, votes, digest); err == nil {
		t.Fatal("unbound fourth vote")
	}
}
