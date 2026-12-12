//go:build linux || windows

package residentagent

import (
	"context"
	"errors"
	"os"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/0disoft/krasis/internal/peerupdate"
)

// A one-shot request names an existing item. It cannot grant consent or
// relax replay filtering for a subsequent native selection.
func (o *Operations) shareShelfItem(ctx context.Context, peer, id string) string {
	if o.localAppData == "" || o.updates.ClipboardPeer() != peer {
		return "rejected"
	}
	item, err := clipboardshelf.Read(o.localAppData, id)
	if errors.Is(err, os.ErrNotExist) {
		return "missing"
	}
	if err != nil || !o.updateAuthorized(ctx, "", peer) {
		return "rejected"
	}
	if len(item.PNG) > 0 {
		err = o.updates.QueueOwnedClipboardImage(ctx, peer, "png", item.PNG)
	} else {
		_, err = o.updates.SyncClipboardLocalChange(ctx, peer, &peerupdate.ClipboardValue{Text: item.Text}, "", true)
	}
	if err != nil {
		return "rejected"
	}
	return "ok"
}

func (o *Operations) offerShelfItem(ctx context.Context, peer, id string) string {
	if o.localAppData == "" {
		return "unavailable"
	}
	item, err := clipboardshelf.Read(o.localAppData, id)
	if errors.Is(err, os.ErrNotExist) {
		return "missing"
	}
	if err != nil || !o.updateAuthorized(ctx, "", peer) {
		return "rejected"
	}
	kind, data := "png", item.PNG
	if len(data) == 0 {
		kind, data = "text", []byte(item.Text)
	}
	if !o.updates.QueueShelf(peer, kind, data) {
		return "offer_unavailable"
	}
	return "ok"
}
