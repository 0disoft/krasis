package localapi

import (
	"strings"
	"testing"
)

func TestShareShelfRequiresOnlyPeerAndItem(t *testing.T) {
	req := ClipboardRequest{Action: "SHARE_SHELF", Peer: strings.Repeat("a", 64), ShelfID: strings.Repeat("b", 32)}
	if !req.Valid() {
		t.Fatal("valid share rejected")
	}
	for _, change := range []func(*ClipboardRequest){
		func(r *ClipboardRequest) { r.Peer = "" },
		func(r *ClipboardRequest) { r.ShelfID = "../" },
		func(r *ClipboardRequest) { r.Action = "SYNC" },
		func(r *ClipboardRequest) { r.Text = new(string) },
		func(r *ClipboardRequest) { r.LocalChanged = true },
		func(r *ClipboardRequest) { r.Ack = req.ShelfID },
		func(r *ClipboardRequest) { r.Data = []byte("payload") },
	} {
		invalid := req
		change(&invalid)
		if invalid.Valid() {
			t.Fatal("accepted mixed request")
		}
	}
}
