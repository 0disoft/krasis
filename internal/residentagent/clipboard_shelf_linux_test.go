package residentagent

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/truststore"
)

func TestLinuxAgentDoesNotQueueMarkerlessShelfReplays(t *testing.T) {
	base := t.TempDir()
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		t.Fatal(err)
	}
	dir.Close()
	paths, _ := productidentity.ResolveWindowsPaths(base)
	manager, err := peerupdate.Open(paths.Root, localapi.AgentGeneration)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	peer := strings.Repeat("a", 64)
	trust := &stubTrustStore{document: truststore.Document{Peers: []truststore.PeerRecord{{Alias: "B", Fingerprint: peer}}}}
	o := &Operations{root: t.Context(), localAppData: base, trust: trust, updates: manager}
	if err := manager.SetClipboardPeer(peer); err != nil {
		t.Fatal(err)
	}

	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	if err := clipboardshelf.PublishLocalCopy(base, clipboardshelf.Draft{Text: "first\r\nprivate"}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := clipboardshelf.PublishLocalCopy(base, clipboardshelf.Draft{PNG: encoded.Bytes()}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}

	// Failed writes leave the earlier clipboard available to the compositor.
	refused := errors.New("clipboard unavailable")
	for _, attempt := range []string{"failed one", "failed two"} {
		if err := clipboardshelf.PublishLocalCopy(base, clipboardshelf.Draft{Text: attempt}, func() error { return refused }); !errors.Is(err, refused) {
			t.Fatal(err)
		}
	}
	replay := "first\nprivate"
	result, err := o.Clipboard(t.Context(), localapi.ClipboardRequest{Action: "SYNC", Peer: peer, Text: &replay})
	if err != nil || result.Code != "ok" || manager.Status().ClipboardTransfer.State != "" {
		t.Fatal("private text was queued or sync failed", result.Code, manager.Status().ClipboardTransfer.State, err)
	}
	result, err = o.ClipboardDecodedImage(t.Context(), localapi.ClipboardRequest{Action: "SYNC", Peer: peer, Format: "png", Data: encoded.Bytes()})
	if err != nil || result.Code != "ok" || manager.Status().ClipboardTransfer.State != "" {
		t.Fatal("private PNG was queued or sync failed", result.Code, manager.Status().ClipboardTransfer.State, err)
	}
	ordinary := "next normal copy"
	result, err = o.Clipboard(t.Context(), localapi.ClipboardRequest{Action: "SYNC", Peer: peer, Text: &ordinary})
	status := manager.Status().ClipboardTransfer
	if err != nil || result.Code != "ok" || status.Direction != "SEND" {
		t.Fatal("ordinary clipboard sharing was not queued", result.Code, status, err)
	}
}

func TestShelfShareIsExplicitAndDoesNotDisableReplayGuard(t *testing.T) {
	base := t.TempDir()
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		t.Fatal(err)
	}
	dir.Close()
	paths, _ := productidentity.ResolveWindowsPaths(base)
	manager, err := peerupdate.Open(paths.Root, localapi.AgentGeneration)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	peer, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	trust := &stubTrustStore{document: truststore.Document{Peers: []truststore.PeerRecord{{Alias: "B", Fingerprint: peer}, {Alias: "C", Fingerprint: other}}}}
	o := &Operations{root: t.Context(), localAppData: base, trust: trust, updates: manager}
	if err := manager.SetClipboardPeer(peer); err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 5, 4))); err != nil {
		t.Fatal(err)
	}
	for _, draft := range []clipboardshelf.Draft{{Title: "test", Text: "ordinary"}, {Title: "test", PNG: data.Bytes()}} {
		if err := clipboardshelf.Add(base, draft); err != nil {
			t.Fatal(err)
		}
		list, err := clipboardshelf.List(base, "")
		if err != nil || len(list.Items) != 1 {
			t.Fatal(err)
		}
		id := list.Items[0].ID
		if err := clipboardshelf.PublishLocalCopy(base, draft, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		request := localapi.ClipboardRequest{Action: "SHARE_SHELF", Peer: other, ShelfID: id}
		check := func(code string) {
			t.Helper()
			r, err := o.Clipboard(t.Context(), request)
			if err != nil || r.Code != code {
				t.Fatal(r.Code, err)
			}
		}
		check("rejected")
		request.Action = "SHELF_OFFER"
		check("offer_unavailable") // trusted but offline
		request.Peer = strings.Repeat("c", 64)
		check("rejected")
		if manager.ClipboardPeer() != peer {
			t.Fatal("offer changed continuous sharing")
		}
		request.Action = "SHARE_SHELF"
		request.Peer = peer
		check("ok")
		_, first, _ := manager.ClipboardInfo(peer)
		check("ok")
		_, second, _ := manager.ClipboardInfo(peer)
		if first == "" || second == "" || first == second {
			t.Fatal("repeated explicit send did not create distinct transfers")
		}
		replay := localapi.ClipboardRequest{Action: "SYNC", Peer: peer, LocalChanged: true}
		if draft.Text != "" {
			replay.Text = &draft.Text
		} else {
			replay.Format = "png"
			replay.Data = draft.PNG
		}
		if result, err := o.Clipboard(t.Context(), replay); err != nil || result.Code != "ok" {
			t.Fatal(err)
		}
		if _, out, _ := manager.ClipboardInfo(peer); out != "" {
			t.Fatal("native replay escaped after explicit send")
		}
		if err := clipboardshelf.Delete(base, id); err != nil {
			t.Fatal(err)
		}
		check("missing")
	}
}
