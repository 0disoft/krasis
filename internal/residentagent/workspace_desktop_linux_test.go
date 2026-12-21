//go:build workspace_preview

package residentagent

import (
	"testing"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/0disoft/krasis/internal/localapi"
)

func TestWorkspaceDesktopLocalCopy(t *testing.T) {
	ctx := t.Context()
	a, b := pairNodes(t, ctx)
	runPair(t, ctx, a, b, "clean")
	attachDesktop(t, a.flowNode)
	o, peer := a.operations, a.run.Review.Peer
	if e := o.updates.SetClipboardPeer(peer); e != nil {
		t.Fatal(e)
	}
	draft := clipboardshelf.Draft{Text: "private shelf selection"}
	if e := clipboardshelf.PublishLocalCopy(o.localAppData, draft, func() error { return nil }); e != nil {
		t.Fatal(e)
	}
	c := deviceFileTestClient(t, a.flowNode)
	if v, e := c.Clipboard(ctx, localapi.ClipboardRequest{Action: "SYNC", Peer: peer, Text: &draft.Text}); e != nil || v.Code != "ok" {
		t.Fatal(v.Code, e)
	}
	if _, id, _ := o.updates.ClipboardInfo(peer); id != "" {
		t.Fatal("private copy sent")
	}
}
