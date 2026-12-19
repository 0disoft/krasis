//go:build linux || windows

package residentagent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func TestLayoutComparisonReadsSavedRoutesWithoutChangingThem(t *testing.T) {
	ctx := t.Context()
	base, a, b := newFlowNode(t, ctx), newFlowNode(t, ctx), newFlowNode(t, ctx)
	ports := newDeviceFilePorts()
	ports.link(t, base, a, "base", "alpha", ports.reserve(t).Addr().String())
	ports.link(t, base, b, "base", "beta", ports.reserve(t).Addr().String())
	first, second := deviceFileTestPeer(t, base, "alpha"), deviceFileTestPeer(t, base, "beta")
	o := base.operations
	o.localAppData = t.TempDir()
	store := base.pairing.trust
	if _, err := store.SetWorkspaceVerticalEdge("alpha", first, "TOP"); err != nil {
		t.Fatal(err)
	}
	overlap := control.EdgeOverlap{Local: control.EdgeSpan{Start: 15, End: 85}, Remote: control.EdgeSpan{Start: 20, End: 95}}
	if _, _, err := store.SetWorkspaceOverlap("alpha", first, overlap); err != nil {
		t.Fatal(err)
	}
	layout := appsettings.ThreeDeviceLayout{First: first, Second: second}
	if err := appsettings.SaveThreeDeviceLayout(o.localAppData, layout); err != nil {
		t.Fatal(err)
	}
	c := deviceFileTestClient(t, base)
	before, err := c.Migration(ctx, v1.Request{Action: "check"})
	if err != nil || before.Comparison != nil {
		t.Fatal("legacy response changed", err)
	}
	report, err := c.CompareMigration(ctx)
	if err != nil || report.Plan != before.Plan || report.Comparison == nil || *report.Comparison != (v1.Comparison{Routes: 4}) {
		t.Fatalf("comparison=%+v code=%s err=%v", report.Comparison, report.Code, err)
	}
	raw, _ := json.Marshal(report)
	if strings.Contains(string(raw), first) || strings.Contains(string(raw), "alpha") {
		t.Fatal("private metadata returned")
	}
	p, peers, err := o.importProposal()
	if err != nil || p.Digest() != before.Plan {
		t.Fatal("proposal changed", err)
	}
	if got, err := appsettings.LoadThreeDeviceLayout(o.localAppData); err != nil || got != layout {
		t.Fatal("layout changed", err)
	}
	key := v1.SeedID("device", first)
	route := p.Hints[key]
	route.To.Span.End--
	p.Hints[key] = route
	digest := p.Digest()
	if got := o.compareLayout(ctx, p, peers); got.Mismatches != 2 || got.Invalid != 0 || digest != p.Digest() {
		t.Fatal("undetected mapping drift or mutated proposal", got)
	}
	route.To.Span.End = 1
	p.Hints[key] = route
	if got := o.compareLayout(ctx, p, peers); got.Invalid != 2 {
		t.Fatal("invalid route counted as valid", got)
	}
	if _, err := store.SetWorkspaceHorizontalEdge("alpha", first, "RIGHT"); err != nil {
		t.Fatal(err)
	}
	report, err = c.CompareMigration(ctx)
	if err != nil || report.Comparison == nil || report.Comparison.Invalid != 1 {
		t.Fatal("ambiguous active layout", report.Comparison, err)
	}
}
