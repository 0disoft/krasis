//go:build linux || windows

package residentagent

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func replaceConnector(t *testing.T, ctx context.Context, a, b pairNode) (pairNode, pairNode, appsettings.LayoutChange) {
	t.Helper()
	// A different identity with the original local workspace journal, as
	// after a reinstall that retained the protected application settings.
	n := pairNode{newFlowNode(t, ctx), b.run}
	n.operations.localAppData = b.operations.localAppData
	now := time.Now()
	fresh, err := n.pairing.identities.OpenTransport(transport.AuthenticatedPeerConnector, now)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := transport.AuthenticatedPeerFromCertificate(fresh.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	key, err := transport.ProductKeyFingerprint(fresh.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	previous := pairState(t, a).Document
	id := previous.Other()
	c := appsettings.LayoutChange{Operation: v1.SeedID("replace", key), Expected: previous.Revision, Replacement: v1.Replacement{
		Device: id, Generation: previous.Devices[id].Generation, OldRole: previous.Role(id), NewRole: v1.SeedID("role", key), NewPin: remote.CertificateSHA256}}
	_, _, err = a.pairing.trust.ReplaceWithCertificate(a.run.Review.Peer, remote, fresh.Leaf.Raw, "replacement", true, now)
	if err != nil {
		t.Fatal(err)
	}
	host, err := a.pairing.identities.OpenTransport(transport.AuthenticatedPeerListener, now)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := transport.AuthenticatedPeerFromCertificate(host.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = n.pairing.trust.ImportWithCertificate(owner, host.Leaf.Raw, "host", true, now); err != nil {
		t.Fatal(err)
	}
	address := newDeviceFilePorts().reserve(t).Addr().String()
	for _, x := range []struct {
		node             *pairNode
		alias, edge, pin string
	}{{&a, "replacement", "RIGHT", remote.CertificateSHA256}, {&n, "host", "LEFT", owner.CertificateSHA256}} {
		if _, err = x.node.pairing.trust.SetConnection(x.alias, truststore.ConnectionSettings{Address: address, Edge: x.edge}); err != nil {
			t.Fatal(err)
		}
		p, _, err := x.node.operations.importProposal()
		if err != nil {
			t.Fatal(err)
		}
		x.node.run.Review.Plan = p.Digest()
		x.node.run.Review.Peer = x.pin
		x.node.run.Review.Send = v1.Permissions{}
		x.node.run.Review.Receive = v1.Permissions{}
	}
	return a, n, c
}

func approveChange(t *testing.T, a, b *pairNode, c appsettings.LayoutChange, old *Operations) {
	t.Helper()
	for _, n := range []*pairNode{a, b} {
		p, err := PreviewReplacement(pairState(t, *n), c)
		if err != nil {
			t.Fatal(err)
		}
		approval := ReplacementApproval{Confirmed: p.Digest}
		if old != nil {
			proof, err := old.SignReplacement(c, transport.AuthenticatedPeerConnector, p.Digest)
			if err != nil || proof.Confirmed != "" {
				t.Fatal("continuity proof", err)
			}
			approval.OldPublic, approval.Signature = proof.OldPublic, proof.Signature
		}
		n.run.Approval = approval
	}
}

func TestPairReplacement(t *testing.T) {
	for _, mode := range []string{"continuity", "lost"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			a, old := pairNodes(t, ctx)
			restore := movePair(t, ctx, a, old)
			prior := pairState(t, a)
			before, err := prior.Document.PairLayout()
			if err != nil {
				t.Fatal(err)
			}
			var signing *Operations
			if mode == "continuity" {
				signing = old.operations
			}
			host, n, c := replaceConnector(t, ctx, a, old)
			c.Replacement.LostKey = mode == "lost"
			approveChange(t, &host, &n, c, signing)
			bad := n
			if signing != nil {
				bad.run.Approval.Signature = make([]byte, ed25519.SignatureSize)
			} else {
				bad.run.Approval.Confirmed = ""
			}
			exchangeLayout(t, ctx, host, bad, c, c, false)
			if s := pairState(t, host); s.Pending != nil || s.Digest != prior.Digest {
				t.Fatal("unapproved change persisted")
			}
			exchangeLayout(t, ctx, host, n, c, c, true)
			exchangeLayout(t, ctx, host, n, c, c, true)
			s := pairState(t, host)
			d := s.Document
			replaced := d.Devices[c.Replacement.Device]
			after, err := d.PairLayout()
			if err != nil || before != after || d.Active != prior.Document.Active || d.Revision != 3 || len(d.Spaces[d.Active].Grants) != 0 ||
				replaced.Generation != 2 || len(replaced.Previous) != 1 || replaced.Previous[0] != a.run.Review.Peer ||
				s.Digest != pairState(t, n).Digest || s.Floor != prior.Floor {
				t.Fatal("invalid replacement", err)
			}
			report := host.operations.Migration(ctx, v1.Request{Action: "pair-status"})
			if report.RemoteKeyGeneration != 2 || report.LocalKeyGeneration != 1 || report.ReplacementState != "no_grants" {
				t.Fatal(report)
			}
			runPair(t, ctx, a, old, "reject")
			runPair(t, ctx, host, n, "reject")
			// Even an old locally accepted transfer must be rejected by the
			// committed document, regardless of what a caller asks to send.
			forgedHost, forgedPeer := host, n
			forgedHost.run.Review.Send.Files = true
			forgedPeer.run.Review.Receive.Files = true
			rejectFile(t, ctx, forgedHost, forgedPeer)
			replay := c
			replay.Expected = 3
			replay.Replacement.Generation = 2
			replay.Replacement.OldRole = c.Replacement.NewRole
			replay.Replacement.NewRole = c.Replacement.OldRole
			replay.Replacement.NewPin = host.run.Review.Plan
			if _, e := d.ReplacePair(3, replay.Replacement); e == nil {
				t.Fatal("retired role accepted with another leaf")
			}
			grant := appsettings.LayoutChange{Operation: v1.SeedID("grant", mode), Expected: 3, Replacement: v1.Replacement{
				Device: c.Replacement.Device, OldRole: c.Replacement.NewRole, Generation: 2, GrantOnly: true, Receive: v1.Permissions{Input: true}}}
			host.run.Review.Send = grant.Replacement.Receive
			n.run.Review.Receive = grant.Replacement.Receive
			approveChange(t, &host, &n, grant, nil)
			exchangeLayout(t, ctx, host, n, grant, grant, true)
			runPair(t, ctx, host, n, "clean")
			runPair(t, ctx, n, host, "reject")
			report = n.operations.Migration(ctx, v1.Request{Action: "pair-status"})
			if report.LocalKeyGeneration != 2 || report.ReplacementState != "permissions_reviewed" {
				t.Fatal(report)
			}
			restore.Expected = 4
			exchangeLayout(t, ctx, host, n, restore, restore, true)
			runPair(t, ctx, host, n, "clean")
			runPair(t, ctx, a, old, "reject")
			s = pairState(t, host)
			if s.Document.Revision != 5 || s.Document.Devices[c.Replacement.Device].Generation != 2 || s.Document.Permissions(s.Document.Local, c.Replacement.Device) != grant.Replacement.Receive {
				t.Fatal("history revived old authority")
			}
			forgedHost, forgedPeer = host, n
			forgedHost.run.Review.Send.Files = true
			forgedPeer.run.Review.Receive.Files = true
			rejectFile(t, ctx, forgedHost, forgedPeer)
		})
	}
}

func rejectFile(t *testing.T, ctx context.Context, a, b pairNode) {
	t.Helper()
	l, r := net.Pipe()
	done := make(chan error, 1)
	published := false
	a.run.Sending = true
	tx := PairTransfer{Format: "file", ID: v1.SeedID("file", "deny"), SHA256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}
	rx := tx
	f, err := os.CreateTemp(t.TempDir(), "partial")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tx.Source = f
	rx.Staging = f
	rx.Publish = func(context.Context) error { published = true; return nil }
	a.run.Transfer = &tx
	b.run.Transfer = &rx
	go func() { done <- a.operations.RunWorkspacePair(ctx, l, a.run) }()
	re := b.operations.RunWorkspacePair(ctx, r, b.run)
	if se := <-done; se == nil || re == nil || published || ctx.Err() != nil {
		t.Fatal("unexpected file acceptance", se, re)
	}
}

func TestPairReplacementCrash(t *testing.T) {
	if base := os.Getenv("KRASIS_TEST_REPLACEMENT_CRASH"); base != "" {
		j, err := appsettings.OpenPairJournal(base)
		if err != nil {
			t.Fatal(err)
		}
		decision := j.State().Pending
		if decision == nil || !decision.Change.Replacement.LostKey {
			t.Fatal("missing replacement")
		}
		if err = j.CommitLayout(*decision); err != nil {
			t.Fatal(err)
		}
		os.Exit(44)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a, old := pairNodes(t, ctx)
	runPair(t, ctx, a, old, "clean")
	host, n, c := replaceConnector(t, ctx, a, old)
	c.Replacement.LostKey = true
	approveChange(t, &host, &n, c, nil)
	for _, node := range []pairNode{host, n} {
		j, err := appsettings.OpenPairJournal(node.operations.localAppData)
		if err != nil {
			t.Fatal(err)
		}
		x, err := j.State().PreviewLayout(c)
		if err != nil {
			t.Fatal(err)
		}
		if j.PrepareLayout(x) == nil {
			t.Fatal("layout endpoint accepted replacement")
		}
		if err = j.PrepareReplacement(x, node.run.Review.Plan); err != nil {
			t.Fatal(err)
		}
		if err = j.Close(); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPairReplacementCrash$")
	cmd.Env = append(os.Environ(), "KRASIS_TEST_REPLACEMENT_CRASH="+host.operations.localAppData)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 44 {
		t.Fatal(err, string(out))
	}
	if report := n.operations.Migration(ctx, v1.Request{Action: "pair-status"}); report.ReplacementState != "replacement_pending" {
		t.Fatal(report)
	}
	runPair(t, ctx, a, old, "reject")
	runPair(t, ctx, host, n, "reject")
	exchangeLayout(t, ctx, host, n, c, c, true)
	if x, y := pairState(t, host), pairState(t, n); x.Document.Revision != 2 || x.Digest != y.Digest || y.Pending != nil {
		t.Fatal("split replacement")
	}
	// Correct a mistaken replacement by moving forward again, never back.
	host2, next, c2 := replaceConnector(t, ctx, host, n)
	approveChange(t, &host2, &next, c2, n.operations)
	exchangeLayout(t, ctx, host2, next, c2, c2, true)
	final := pairState(t, host2)
	dev := final.Document.Devices[c.Replacement.Device]
	if dev.Generation != 3 || len(dev.Previous) != 2 || dev.Previous[0] != a.run.Review.Peer || dev.Previous[1] != host.run.Review.Peer ||
		len(final.Document.Spaces[final.Document.Active].Grants) != 0 {
		t.Fatal("incorrect retired generations")
	}
	runPair(t, ctx, host, n, "reject")
}

func TestPairReplacementFreshProfile(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a, b := pairNodes(t, ctx)
	movePair(t, ctx, a, b)
	host, n, c := replaceConnector(t, ctx, a, b)
	c.Replacement.LostKey = true
	n.operations.localAppData = t.TempDir()
	plan, _, err := n.operations.importProposal()
	if err != nil {
		t.Fatal(err)
	}
	stage := n.operations.Migration(ctx, v1.Request{Action: "stage", Operation: v1.SeedID("stage", "replacement"), Plan: plan.Digest()})
	if !stage.Staged {
		t.Fatal(stage)
	}
	n.run.Stage, n.run.Review.Plan = stage.Revision, plan.Digest()
	host.run.FreshReplacement, n.run.FreshReplacement = true, true
	prior := pairState(t, host)
	review, err := PreviewReplacement(prior, c)
	if err != nil {
		t.Fatal(err)
	}
	host.run.Approval.Confirmed = review.Digest
	n.run.Approval.Confirmed = prior.Digest
	exchangeLayout(t, ctx, host, n, c, c, false)
	if pairState(t, n).Stage != 0 {
		t.Fatal("unapproved seed persisted")
	}
	n.run.Approval.Confirmed = review.Digest
	exchangeLayout(t, ctx, host, n, c, c, true)
	x, y := pairState(t, host), pairState(t, n)
	if x.Digest != y.Digest || y.Document.Local != prior.Document.Other() || len(y.History) != 2 || y.Floor != prior.Floor ||
		len(y.Document.Spaces[y.Document.Active].Grants) != 0 {
		t.Fatal("fresh replacement lost history or imported authority")
	}
	host.run.FreshReplacement, n.run.FreshReplacement = false, false
	runPair(t, ctx, host, n, "reject")
	grant := appsettings.LayoutChange{Operation: v1.SeedID("grant", "fresh"), Expected: 3, Replacement: v1.Replacement{
		Device: c.Replacement.Device, OldRole: c.Replacement.NewRole, Generation: 2, GrantOnly: true, Send: v1.Permissions{Input: true}}}
	n.run.Review.Send = grant.Replacement.Send
	host.run.Review.Receive = grant.Replacement.Send
	approveChange(t, &host, &n, grant, nil)
	exchangeLayout(t, ctx, host, n, grant, grant, true)
	runPair(t, ctx, n, host, "clean")
	runPair(t, ctx, host, n, "reject")
}
