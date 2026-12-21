//go:build linux || windows

package residentagent

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func exchangeLayout(t *testing.T, ctx context.Context, a, b pairNode, x, y appsettings.LayoutChange, success bool) {
	t.Helper()
	a.run.Layout = &x
	b.run.Layout = &y
	l, r := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- a.operations.RunWorkspacePair(ctx, l, a.run) }()
	re := b.operations.RunWorkspacePair(ctx, r, b.run)
	le := <-done
	if ctx.Err() != nil || (le == nil) != success || (re == nil) != success {
		t.Fatal("layout decision", le, re)
	}
}

func movePair(t *testing.T, ctx context.Context, a, b pairNode) appsettings.LayoutChange {
	t.Helper()
	runPair(t, ctx, a, b, "clean")
	s := pairState(t, a)
	layout, err := s.LayoutAt(1)
	if err != nil {
		t.Fatal(err)
	}
	layout.Route.From.Edge = control.ScreenEdgeTop
	layout.Route.To.Edge = control.ScreenEdgeBottom
	layout.Route.From.Span = control.EdgeSpan{Start: 12, End: 80}
	c := appsettings.LayoutChange{Operation: v1.SeedID("edit", "vertical"), Expected: 1, Edit: layout}
	exchangeLayout(t, ctx, a, b, c, c, true)
	if x := pairState(t, b); x.Document.Revision != 2 || len(x.History) != 1 || x.Floor != s.Floor {
		t.Fatal("missing initial layout or regressed term")
	}
	return appsettings.LayoutChange{Operation: v1.SeedID("restore", "horizontal"), Expected: 2, Restore: 1}
}

func TestPairLayoutRestore(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a, b := pairNodes(t, ctx)
	restore := movePair(t, ctx, a, b)
	runPair(t, ctx, b, a, "clean")
	before := pairState(t, b)
	preview, e := deviceFileTestClient(t, b.flowNode).Migration(ctx, v1.Request{Action: "layout-preview", Expected: 1})
	if e != nil || preview.Code != "layout_checked" || preview.PreviewRevision != 1 || preview.LayoutRevision != 2 || preview.Plan != "" || preview.Operation != "" {
		t.Fatal(preview, e)
	}
	other := restore
	other.Operation = v1.SeedID("restore", "other")
	exchangeLayout(t, ctx, a, b, restore, other, false)
	if s := pairState(t, b); s.Pending != nil || s.Digest != before.Digest {
		t.Fatal("mismatched review mutated state")
	}
	exchangeLayout(t, ctx, a, b, restore, restore, true)
	exchangeLayout(t, ctx, a, b, restore, restore, true)
	x, y := pairState(t, a), pairState(t, b)
	if x.Document.Revision != 3 || x.Digest != y.Digest || x.Pending != nil || y.Pending != nil || y.Floor != before.Floor {
		t.Fatal("non-idempotent restore")
	}
	current, err := x.LayoutAt(3)
	if err != nil || current != before.History[0].Layout {
		t.Fatal("restored wrong geometry", err)
	}
	client := deviceFileTestClient(t, a.flowNode)
	report, err := client.Migration(ctx, v1.Request{Action: "pair-status"})
	if err != nil || report.LayoutRevision != 3 || report.OldestLayoutRevision != 1 || report.LayoutPending || report.Revision != 1 {
		t.Fatal(report, err)
	}
	undo := appsettings.LayoutChange{Operation: v1.SeedID("undo", "vertical"), Expected: 3, Restore: 2}
	exchangeLayout(t, ctx, a, b, undo, undo, true)
	exchangeLayout(t, ctx, a, b, restore, restore, false)
	latest := pairState(t, b)
	l, err := latest.LayoutAt(4)
	if err != nil || l.Route.From.Edge != control.ScreenEdgeTop || latest.Document.Revision != 4 {
		t.Fatal("undo failed", err)
	}
	runPair(t, ctx, a, b, "clean")
	runPair(t, ctx, b, a, "clean")
	a.run.Withdraw, b.run.Withdraw = true, true
	left, right := net.Pipe()
	finish := make(chan error, 1)
	go func() { finish <- a.operations.RunWorkspacePair(ctx, left, a.run) }()
	if err = b.operations.RunWorkspacePair(ctx, right, b.run); err != nil {
		t.Fatal(err)
	}
	if err = <-finish; err != nil {
		t.Fatal(err)
	}
	for _, n := range []pairNode{a, b} {
		state := pairState(t, n)
		if !state.Retired || state.Last != nil || len(state.History) != 0 || state.Document.Revision != 4 || !appsettings.LegacyInputAllowed(n.operations.localAppData) {
			t.Fatal("downgrade fence")
		}
	}
}

func TestPairLayoutKeepsCurrentAuthority(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	a, b := pairNodes(t, ctx)
	restore := movePair(t, ctx, a, b)
	s := pairState(t, a)
	old := s.History[0].Layout
	d := s.Document.Clone()
	space := d.Spaces[d.Active]
	space.Grants[0].Input = false
	space.Grants[0].Files = false
	space.Grants[0].Revision = 2
	restored, err := d.WithLayout(2, old)
	if err != nil || restored.Spaces[d.Active].Grants[0] != space.Grants[0] {
		t.Fatal("restored old grant", err)
	}
	screen := d.Displays[old.Route.From.Display]
	screen.Confirmed = false
	d.Displays[old.Route.From.Display] = screen
	dev := d.Devices[old.Second]
	dev.Revoked = true
	d.Devices[old.Second] = dev
	preview := old.Review(d)
	if len(preview.UnconfirmedDisplays) != 1 || len(preview.UnavailableDevices) != 1 {
		t.Fatal(preview)
	}
	if _, err = d.WithLayout(2, old); err == nil {
		t.Fatal("revoked display accepted")
	}
	if _, err = b.pairing.trust.SetInboundControl(b.run.Review.Peer, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	exchangeLayout(t, ctx, a, b, restore, restore, false)
	runPair(t, ctx, a, b, "reject")
	if pairState(t, b).Document.Revision != 2 {
		t.Fatal("stale authority applied")
	}
	if _, err = b.pairing.trust.Revoke(b.run.Review.Peer, time.Now()); err != nil {
		t.Fatal(err)
	}
	revoked := b.operations.Migration(ctx, v1.Request{Action: "layout-preview", Expected: 1})
	if revoked.Code != "review_required" || revoked.UnavailableDevices != 1 || !revoked.Outdated {
		t.Fatal(revoked)
	}
}

func TestPairLayoutCrash(t *testing.T) {
	if base := os.Getenv("KRASIS_TEST_LAYOUT_CRASH"); base != "" {
		j, err := appsettings.OpenPairJournal(base)
		if err != nil {
			t.Fatal(err)
		}
		s := j.State()
		if s.Pending == nil {
			t.Fatal("missing decision")
		}
		if err = j.CommitLayout(*s.Pending); err != nil {
			t.Fatal(err)
		}
		os.Exit(43)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a, b := pairNodes(t, ctx)
	restore := movePair(t, ctx, a, b)
	// Both durable prepares exist. Only A reaches commit before process loss.
	for _, n := range []pairNode{a, b} {
		j, err := appsettings.OpenPairJournal(n.operations.localAppData)
		if err != nil {
			t.Fatal(err)
		}
		x, err := j.State().PreviewLayout(restore)
		if err != nil {
			t.Fatal(err)
		}
		if err = j.PrepareLayout(x); err != nil {
			t.Fatal(err)
		}
		if j.Reserve(3, false) == nil {
			t.Fatal("reserved during prepare")
		}
		if err = j.Close(); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPairLayoutCrash$")
	cmd.Env = append(os.Environ(), "KRASIS_TEST_LAYOUT_CRASH="+a.operations.localAppData)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 43 {
		t.Fatal(err, string(out))
	}
	if pairState(t, a).Document.Revision != 3 || pairState(t, b).Document.Revision != 2 {
		t.Fatal("missing split decision")
	}
	runPair(t, ctx, a, b, "reject")
	runPair(t, ctx, b, a, "reject")
	// Reconstruct the retry solely from the two local journals.
	x, y := pairState(t, a), pairState(t, b)
	if x.Last == nil || y.Pending == nil {
		t.Fatal("lost replay records")
	}
	exchangeLayout(t, ctx, a, b, x.Last.Change, y.Pending.Change, true)
	if x, y := pairState(t, a), pairState(t, b); x.Document.Revision != 3 || x.Digest != y.Digest || y.Pending != nil {
		t.Fatal("split decision remained")
	}
	runPair(t, ctx, a, b, "clean")
}

func TestPairLayoutRetention(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a, b := pairNodes(t, ctx)
	runPair(t, ctx, a, b, "clean")
	for i := uint64(1); i <= 18; i++ {
		s := pairState(t, a)
		layout, err := s.LayoutAt(i)
		if err != nil {
			t.Fatal(err)
		}
		layout.Route.From.Span.Start = int32(i) + 2
		change := appsettings.LayoutChange{Operation: v1.SeedID("retention", strconv.FormatUint(i, 10)), Expected: i, Edit: layout}
		exchangeLayout(t, ctx, a, b, change, change, true)
	}
	s := pairState(t, a)
	if len(s.History) != 16 || s.History[15].Revision != 3 {
		t.Fatal("wrong history range")
	}
	if _, err := s.LayoutAt(2); !errors.Is(err, v1.ErrStale) {
		t.Fatal("expired revision accepted")
	}
	restore := appsettings.LayoutChange{Operation: v1.SeedID("restore", "oldest"), Expected: 19, Restore: 3}
	exchangeLayout(t, ctx, a, b, restore, restore, true)
	exchangeLayout(t, ctx, a, b, restore, restore, true)
	if s := pairState(t, b); s.Document.Revision != 20 || s.History[15].Revision != 4 {
		t.Fatal("retry duplicated a restore after eviction")
	}
}
