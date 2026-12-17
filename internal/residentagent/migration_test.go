//go:build linux || windows

package residentagent

import (
	"context"
	"encoding/json"
	"github.com/0disoft/krasis/internal/appsettings"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMigrationAgentStageRollback(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a, b := newFlowNode(t, ctx), newFlowNode(t, ctx)
	root := t.TempDir()
	a.operations.localAppData = root
	ports := newDeviceFilePorts()
	ports.link(t, a, b, "host", "target", ports.reserve(t).Addr().String())
	fp := deviceFileTestPeer(t, a, "target")
	c := deviceFileTestClient(t, a)
	run := func(req v1.Request, code string) v1.Report {
		t.Helper()
		r, err := c.Migration(ctx, req)
		if err != nil || r.Code != code {
			t.Fatal(code, r, err)
		}
		raw, _ := json.Marshal(r)
		if strings.Contains(string(raw), fp) || strings.Contains(string(raw), "target") {
			t.Fatal("reported private device metadata")
		}
		return r
	}
	check := v1.Request{Action: "check"}
	initial := run(check, "checked")
	if initial.Devices != 1 || initial.Routes != 1 || initial.Staged || initial.Revision != 0 {
		t.Fatal(initial)
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
		t.Fatal("check mutated settings", files, err)
	}
	req := v1.Request{Action: "stage", Operation: strings.Repeat("a", 32), Plan: initial.Plan}
	if _, err := appsettings.SetDeviceGroup(root, fp, "Work"); err != nil {
		t.Fatal(err)
	}
	run(req, "stale")
	req.Plan = run(check, "checked").Plan
	staged := run(req, "staged")
	if staged.Revision != 1 || !staged.Staged || staged != run(req, "staged") {
		t.Fatal("non-idempotent stage")
	}
	disk, err := appsettings.ReadStage(root)
	if err != nil || disk.Proposal == nil {
		t.Fatal(err)
	}
	for _, s := range disk.Proposal.Workspace.Spaces {
		if len(s.Grants) > 0 {
			t.Fatal("synthesized grant")
		}
	}
	for _, v := range disk.Proposal.Workspace.Displays {
		if v.Confirmed {
			t.Fatal("inferred physical screen")
		}
	}
	rollback := v1.Request{Action: "rollback", Expected: 1, Operation: strings.Repeat("b", 32)}
	undone := run(rollback, "rolled_back")
	if undone.Revision != 2 || undone.Staged || run(rollback, "rolled_back") != undone {
		t.Fatal(undone)
	}
	run(req, "stale")
	prior := run(v1.Request{Action: "status", Operation: req.Operation}, "previous_stage")
	if prior.Revision != 1 || prior.Plan != req.Plan || prior.Staged {
		t.Fatal(prior)
	}
	req.Expected = 2
	run(req, "stale")
	if run(v1.Request{Action: "status"}, "rolled_back") != undone {
		t.Fatal("receipt lost")
	}
	if deviceFileTestPeer(t, a, "target") != fp {
		t.Fatal("live profile changed")
	}
	groups, err := appsettings.LoadDeviceGroups(root)
	if err != nil || groups[fp] != "Work" {
		t.Fatal("existing preferences lost", err)
	}
}
