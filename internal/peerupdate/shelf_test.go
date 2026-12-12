//go:build linux || windows

package peerupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestShelfExchangeBothRoles(t *testing.T) {
	for _, push := range []bool{true, false} {
		for _, kind := range []string{"text", "png"} {
			sender := openFileAgentGeneration(t, t.TempDir(), 627)
			receiver := openFileAgentGeneration(t, t.TempDir(), 627)
			a, b, c := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
			if err := sender.SetClipboardPeer(c); err != nil {
				t.Fatal(err)
			}
			if err := receiver.SetClipboardPeer(c); err != nil {
				t.Fatal(err)
			}
			observe := func(dst, src *Manager, source, dest string) {
				body, err := json.Marshal(src.info(dest))
				if err != nil {
					t.Fatal(err)
				}
				info, err := readPeerInfo(bytes.NewReader(body))
				if err != nil {
					t.Fatal(err)
				}
				dst.observePeer(source, info)
			}
			observe(sender, receiver, b, a)
			data := []byte("one-shot")
			if kind == "png" {
				var buf bytes.Buffer
				if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
					t.Fatal(err)
				}
				data = buf.Bytes()
			}
			if !sender.QueueShelf(b, kind, data) {
				t.Fatal("offer")
			}
			observe(receiver, sender, a, b)
			offers := receiver.ShelfOffers()
			if len(offers) != 1 || offers[0].Peer != a || offers[0].Kind != kind || sender.info(c).Shelf != nil {
				t.Fatal(offers)
			}
			id := offers[0].ID
			allow := func() bool { return true }
			if receiver.receiveShelf(a, id, bytes.NewReader(data), int64(len(data)), allow) {
				t.Fatal("unsolicited")
			}
			if _, ok := receiver.DecideShelf(t.Context(), c, id, true); ok {
				t.Fatal("wrong peer")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			got := make(chan ClipboardValue, 1)
			go func() { v, _ := receiver.DecideShelf(ctx, a, id, true); got <- v }()
			for receiver.info(a).ShelfWant != id && ctx.Err() == nil {
				time.Sleep(time.Millisecond)
			}
			observe(sender, receiver, b, a)
			listener, client, remote, local := sender, receiver, a, b
			if push {
				listener, client, remote, local = receiver, sender, b, a
			}
			srv := httptest.NewTLSServer(listener.handler(local, allow))
			client.exchangeShelf(ctx, srv.Client(), strings.TrimPrefix(srv.URL, "https://"), remote, allow)
			v := <-got
			srv.Close()
			cancel()
			if kind == "text" && v.Text != string(data) || kind == "png" && !bytes.Equal(v.Data, data) {
				t.Fatal("not delivered", kind, push)
			}
			if sender.ClipboardPeer() != c || receiver.ClipboardPeer() != c || len(receiver.ShelfOffers()) != 0 || sender.info(b).Shelf != nil {
				t.Fatal("changed grant or replayed")
			}
			if receiver.receiveShelf(a, id, bytes.NewReader(data), int64(len(data)), allow) {
				t.Fatal("replay")
			}
		}
	}
}
func TestShelfDeclineExpiryAndTrust(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
		sender := &Manager{generation: 627}
		receiver := &Manager{generation: 627}
		sender.observePeer(b, PeerInfo{Generation: 626})
		if sender.QueueShelf(b, "text", []byte("test")) {
			t.Fatal("legacy")
		}
		sender.observePeer(b, PeerInfo{Generation: 627})
		if !sender.QueueShelf(b, "text", []byte("test")) {
			t.Fatal("enqueue")
		}
		receiver.observePeer(a, sender.info(b))
		id := sender.info(b).Shelf.ID
		if _, ok := receiver.DecideShelf(t.Context(), a, id, false); !ok || len(receiver.ShelfOffers()) != 0 {
			t.Fatal("decline")
		}
		for _, tc := range []struct {
			peer  string
			allow bool
		}{{b, false}, {a, true}} {
			req := httptest.NewRequest(http.MethodGet, shelfPath, nil)
			req.Header.Set(shelfHeader, id)
			w := httptest.NewRecorder()
			sender.handler(tc.peer, func() bool { return tc.allow }).ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatal(w.Code)
			}
		}
		time.Sleep(shelfTTL + time.Second)
		if sender.info(b).Shelf != nil {
			t.Fatal("not expired")
		}
	})
}
