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
