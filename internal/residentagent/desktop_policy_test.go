//go:build linux || windows

package residentagent

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestDesktopPolicyThroughLocalAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	a, b := newFlowNode(t, ctx), newFlowNode(t, ctx)
	ports := newDeviceFilePorts()
	ports.link(t, a, b, "base", "right", ports.reserve(t).Addr().String())
	m, err := peerupdate.Open(filepath.Dir(a.control), localapi.AgentGeneration)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	a.operations.updates = m
	a.operations.localAppData = t.TempDir()
	peer := deviceFileTestPeer(t, a, "right")
	c := deviceFileTestClient(t, a)
	d := &runtimeDiagnostics{applied: &a.operations.appliedInputs}
	d.inputWait = &a.operations.inputWait
	d.ObserveInputQueueWait(time.Second) // Control traffic is excluded.
	if report, err := c.InputWait(ctx); err != nil || report != (localapi.InputWait{}) {
		t.Fatal(report, err)
	}
	for range 19 {
		d.ObserveQueuedInputDelay(250 * time.Microsecond)
	}
	d.ObserveQueuedInputDelay(100*time.Millisecond + time.Nanosecond)
	for range 2 {
		if report, err := c.InputWait(ctx); err != nil || report != (localapi.InputWait{Count: 20, P95: 250, P99: -1}) {
			t.Fatal(report, err)
		}
	}
	d.ObserveDestinationInputDisposition(application.InputDispositionRetiredDrained)
	d.ObserveDestinationInputDisposition(application.InputDispositionRejected)
	d.ObserveDestinationInputDisposition(application.InputDispositionApplied)
	if stages, err := c.HandoffStages(ctx); err != nil || stages.Applied != 1 {
		t.Fatal(stages, err)
	}
	if report, err := c.HandoffTimings(ctx); err != nil || report.Count != 0 {
		t.Fatal(report, err)
	}
	for _, tc := range []struct{ action, want string }{
		{"LIMIT_TEXT", "ok"}, {"ENABLE", "rejected"}, {"ENABLE_IMAGES", "rejected"}, {"ENABLE_TEXT", "ok"}, {"LIMIT_ALL", "rejected"}, {"DISABLE", "ok"}, {"LIMIT_IMAGES", "ok"}, {"ENABLE", "rejected"}, {"ENABLE_TEXT_SESSION", "ok"}, {"DISABLE", "ok"},
	} {
		v, err := c.Clipboard(ctx, localapi.ClipboardRequest{Action: tc.action, Peer: peer})
		if err != nil || v.Code != tc.want {
			t.Fatal(tc.action, v.Code, err)
		}
	}
	for _, action := range []string{"INSPECT", "INSPECT_FEATURES"} {
		v, err := c.Update(ctx, localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: action, Peer: peer})
		if err != nil || (v.Features != nil) != (action == "INSPECT_FEATURES") || v.RecoveryName != "" {
			t.Fatal(action, v.Code, err)
		}
	}
}
