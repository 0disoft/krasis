//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

type previewPair struct {
	nodes    [2]pairNode
	clients  [2]*localapi.Client
	requests [2]localapi.CutoverRequest
}

func newPreviewPair(t *testing.T, ctx context.Context) *previewPair {
	t.Helper()
	a, b := pairNodes(t, ctx)
	return previewNodes(t, a, b)
}
func previewNodes(t *testing.T, a, b pairNode) *previewPair {
	p := &previewPair{nodes: [2]pairNode{a, b}}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := uint16(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	for i, n := range p.nodes {
		p.clients[i] = deviceFileTestClient(t, n.flowNode)
		p.requests[i] = localapi.CutoverRequest{Operation: n.run.Operation, Revision: 1, Stage: n.run.Stage, Port: port, Review: n.run.Review}
	}
	return p
}

func (p *previewPair) review(t *testing.T, ctx context.Context, intent string) {
	t.Helper()
	for i, c := range p.clients {
		q := &p.requests[i]
		q.Intent, q.Approval = intent, ""
		result, err := c.Cutover(ctx, *q)
		if err != nil || result.Code != "review" || !v1.ValidHex(result.Approval, 64) || result.Edge != [2]string{"RIGHT", "LEFT"}[i] {
			t.Fatal("review", i, result.Code, result.Edge, err)
		}
		q.Approval = result.Approval
	}
}

func (p *previewPair) both(t *testing.T, ctx context.Context, want string) {
	t.Helper()
	done := make(chan string, 2)
	for i, c := range p.clients {
		go func() {
			result, e := c.Cutover(ctx, p.requests[i])
			if e != nil {
				done <- e.Error()
				return
			}
			done <- result.Code
		}()
	}
	x, y := <-done, <-done
	if x != want || y != want {
		t.Fatalf("want %s, got %s and %s", want, x, y)
	}
}

func TestJointCutover(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	p := newPreviewPair(t, ctx)
	p.review(t, ctx, "activate")
	q := p.requests[0]
	q.Review.Receive.Files = false
	if r, e := p.clients[0].Cutover(ctx, q); e != nil || r.Code != "blocked" {
		t.Fatal("changed approval", e, r.Code)
	}
	for _, n := range p.nodes {
		if !appsettings.LegacyInputAllowed(n.operations.localAppData) {
			t.Fatal("review wrote pair state")
		}
	}
	p.requests[1].Review.Send.Files = false
	p.review(t, ctx, "activate")
	p.both(t, ctx, "peer_unconfirmed")
	for _, n := range p.nodes {
		if !appsettings.LegacyInputAllowed(n.operations.localAppData) {
			t.Fatal("mismatch prepared")
		}
	}
	p.requests[1].Review.Send.Files = true
	p.review(t, ctx, "activate")
	p.both(t, ctx, "activated")
	p.both(t, ctx, "activated")
	for _, n := range p.nodes {
		s := pairState(t, n)
		if !s.Committed || s.Outstanding || s.Floor != 1 || s.Operation != n.run.Operation || appsettings.LegacyInputAllowed(n.operations.localAppData) {
			t.Fatal("activation started input or lost fence")
		}
		res, err := n.operations.Connect(ctx, localapi.OperationRequest{PeerAlias: "host"})
		if err != nil || res.Code != "workspace_active" {
			t.Fatal("legacy admission", res.Code, err)
		}
	}
	prior := p.requests[0]
	p.review(t, ctx, "withdraw")
	p.both(t, ctx, "withdrawn")
	p.both(t, ctx, "withdrawn")
	for i, n := range p.nodes {
		if !appsettings.LegacyInputAllowed(n.operations.localAppData) || pairState(t, n).Floor != 1 || deviceFileTestPeer(t, n.flowNode, [2]string{"target", "host"}[i]) != n.run.Review.Peer {
			t.Fatal("retirement lost pairing")
		}
	}
	if r, err := p.clients[0].Cutover(ctx, prior); err != nil || r.Code != "blocked" {
		t.Fatal("resurrected operation")
	}
}

func TestJointCutoverCrash(t *testing.T) {
	type crash struct {
		Base     string
		Request  localapi.CutoverRequest
		Document v1.Document
	}
	if path := os.Getenv("KRASIS_TEST_JOINT_CRASH"); path != "" {
		raw, e := os.ReadFile(path)
		var c crash
		if e != nil || json.Unmarshal(raw, &c) != nil {
			t.Fatal("read crash fixture", e)
		}
		j, e := appsettings.OpenPairJournal(c.Base)
		if e != nil {
			t.Fatal(e)
		}
		if e = j.Prepare(c.Request.Operation, c.Request.Review.Plan, c.Request.Stage, c.Document); e != nil {
			t.Fatal(e)
		}
		os.Exit(45)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	p := newPreviewPair(t, ctx)
	p.review(t, ctx, "activate")
	a, b := p.nodes[0], p.nodes[1]
	prop, _, e := a.operations.importProposal()
	if e != nil {
		t.Fatal(e)
	}
	keys := [2]string{}
	for i, n := range p.nodes {
		cert, err := n.pairing.identities.OpenTransport([]transport.AuthenticatedPeerRole{transport.AuthenticatedPeerListener, transport.AuthenticatedPeerConnector}[i], time.Now())
		if err != nil {
			t.Fatal(err)
		}
		keys[i], err = transport.ProductKeyFingerprint(cert.Leaf)
		if err != nil {
			t.Fatal(err)
		}
	}
	d, e := prop.PairDocument(a.run.Review, b.run.Review.Peer, keys[0], keys[1])
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(crash{a.operations.localAppData, p.requests[0], d})
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "decision.json")
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestJointCutoverCrash$")
	cmd.Env = append(os.Environ(), "KRASIS_TEST_JOINT_CRASH="+path)
	out, e := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(e, &exit) || exit.ExitCode() != 45 {
		t.Fatal(e, string(out))
	}
	if appsettings.LegacyInputAllowed(a.operations.localAppData) || !appsettings.LegacyInputAllowed(b.operations.localAppData) || pairState(t, a).Committed {
		t.Fatal("expected one durable prepare")
	}
	p.both(t, ctx, "activated")
	if !pairState(t, a).Committed || !pairState(t, b).Committed {
		t.Fatal("split commit")
	}
}

// Break only the final authenticated reply, after the connector persisted
// its decision. This does not depend on TLS record boundaries.
type loseDecisionReply struct {
	net.Conn
	base     string
	withdraw bool
	dropped  bool
}

func (c *loseDecisionReply) Write(p []byte) (int, error) {
	s, err := appsettings.ReadPairState(c.base)
	if err == nil && (c.withdraw && s.Retired || !c.withdraw && s.Committed) {
		c.dropped = true
		c.Close()
		return 0, net.ErrClosed
	}
	return c.Conn.Write(p)
}

func TestJointCutoverLostReply(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	p := newPreviewPair(t, ctx)
	for _, intent := range []string{"activate", "withdraw"} {
		p.review(t, ctx, intent)
		left, right := net.Pipe()
		drop := &loseDecisionReply{Conn: right, base: p.nodes[1].operations.localAppData, withdraw: intent == "withdraw"}
		done := make(chan error, 2)
		for i, n := range p.nodes {
			go func() {
				raw := []net.Conn{left, drop}[i]
				defer raw.Close()
				j, e := appsettings.OpenPairJournal(n.operations.localAppData)
				if e != nil {
					done <- e
					return
				}
				r := n.run
				r.decisionOnly, r.Sending, r.Withdraw = true, true, intent == "withdraw"
				l, e := n.operations.preparePair(ctx, raw, r, j)
				var result localapi.CutoverResult
				if e == nil {
					e = agreeCutover(l, p.requests[i], i == 0, &result)
				}
				if e == nil || result.Code != "replay" {
					e = errors.New("missing replay status")
				} else {
					e = nil
				}
				done <- errors.Join(e, j.Close())
			}()
		}
		for range 2 {
			if e := <-done; e != nil {
				t.Fatal(intent, e)
			}
		}
		if !drop.dropped || ctx.Err() != nil {
			t.Fatal("reply not dropped")
		}
		want := "activated"
		if intent == "withdraw" {
			want = "withdrawn"
		}
		before := pairState(t, p.nodes[0])
		p.both(t, ctx, want)
		after := pairState(t, p.nodes[0])
		if before.Floor != after.Floor || before.Operation != after.Operation || before.Retired != after.Retired || before.Committed != after.Committed {
			t.Fatal("replay changed durable result")
		}
	}
}

func TestJointCutoverPreservesStopAndFloor(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	p := newPreviewPair(t, ctx)
	a, b := p.nodes[0], p.nodes[1]
	runPair(t, ctx, a, b, "clean")
	prior := pairState(t, a)
	if prior.Floor <= 1 {
		t.Fatal("missing input history")
	}
	for _, n := range p.nodes {
		if err := appsettings.SaveResume(n.operations.localAppData, appsettings.Resume{ManualStop: true}); err != nil {
			t.Fatal(err)
		}
	}
	p.review(t, ctx, "activate")
	p.both(t, ctx, "activated")
	runPair(t, ctx, a, b, "reject")
	p.review(t, ctx, "withdraw")
	p.both(t, ctx, "withdrawn")
	for _, n := range p.nodes {
		resume, e := appsettings.LoadResume(n.operations.localAppData)
		if e != nil || !resume.ManualStop || pairState(t, n).Floor != prior.Floor {
			t.Fatal("lost stop or floor", e)
		}
	}
}
