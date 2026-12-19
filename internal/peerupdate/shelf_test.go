//go:build linux || windows

package peerupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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

type interruptedShelfWriter struct {
	http.ResponseWriter
	duringWrite func()
}

func (w interruptedShelfWriter) Write(p []byte) (int, error) {
	w.duringWrite()
	n, _ := w.ResponseWriter.Write(p[:len(p)/2])
	return n, context.Canceled
}

func TestShelfInterruptedDownloadRetainsOnlyCurrentOffer(t *testing.T) {
	for _, replace := range []bool{false, true} {
		sender := openFileAgentGeneration(t, t.TempDir(), ShelfGeneration)
		peer := strings.Repeat("a", 64)
		sender.observePeer(peer, PeerInfo{Generation: ShelfGeneration})
		payload := []byte("selected item")
		if !sender.QueueShelf(peer, "text", payload) {
			t.Fatal("offer")
		}
		id := sender.info(peer).Shelf.ID
		get := func(w http.ResponseWriter) {
			// A reconnect can use a new handler while the old response is retiring.
			h := sender.handler(peer, func() bool { return true })
			req := httptest.NewRequest(http.MethodGet, shelfPath, nil)
			req.Header.Set(shelfHeader, id)
			h.ServeHTTP(w, req)
		}
		first := httptest.NewRecorder()
		get(interruptedShelfWriter{first, func() {
			duplicate := httptest.NewRecorder()
			get(duplicate)
			if duplicate.Code != http.StatusForbidden {
				t.Fatal("concurrent duplicate")
			}
			if replace && !sender.QueueShelf(peer, "text", []byte("replacement")) {
				t.Fatal("replace")
			}
		}})
		if first.Body.Len() != len(payload)/2 {
			t.Fatal("missing partial response")
		}
		offer := sender.info(peer).Shelf
		if offer == nil || (offer.ID == id) == replace {
			t.Fatal("pending offer lost or replaced incorrectly", offer)
		}
		retry := httptest.NewRecorder()
		get(retry)
		if replace {
			if retry.Code != http.StatusForbidden || sender.info(peer).Shelf.ID != offer.ID {
				t.Fatal("stale retry")
			}
			continue
		}
		if retry.Code != http.StatusOK || !bytes.Equal(retry.Body.Bytes(), payload) {
			t.Fatal("retry failed")
		}
		replay := httptest.NewRecorder()
		get(replay)
		if replay.Code != http.StatusForbidden {
			t.Fatal("completed item replayed")
		}
	}
}

func TestShelfCanceledReadCannotCompleteNewAcceptance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		peer, id := strings.Repeat("a", 64), strings.Repeat("b", 32)
		receiver := &Manager{generation: ShelfGeneration}
		receiver.observePeer(peer, PeerInfo{Generation: ShelfGeneration, Shelf: &ShelfOffer{ID: id, Kind: "text", Size: 3}})
		type answer struct {
			value ClipboardValue
			ok    bool
		}
		accept := func(ctx context.Context) <-chan answer {
			t.Helper()
			result := make(chan answer, 1)
			go func() { v, ok := receiver.DecideShelf(ctx, peer, id, true); result <- answer{v, ok} }()
			synctest.Wait()
			if receiver.info(peer).ShelfWant != id {
				t.Fatal("acceptance not advertised")
			}
			return result
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		first := accept(ctx)
		allow := func() bool { return true }
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()
		late := make(chan bool, 1)
		go func() { late <- receiver.receiveShelf(peer, id, reader, 3, allow) }()
		// Deliver only a prefix so cancellation happens inside the original read.
		if _, err := writer.Write([]byte("o")); err != nil {
			t.Fatal(err)
		}
		cancel()
		if got := <-first; got.ok || got.value.Text != "" || len(got.value.Data) != 0 {
			t.Fatal("canceled request delivered a value")
		}
		if receiver.info(peer).ShelfWant != "" || len(receiver.ShelfOffers()) != 1 {
			t.Fatal("cancellation consumed the offer or retained the request")
		}
		second := accept(t.Context())
		if _, err := writer.Write([]byte("ld")); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if <-late {
			t.Fatal("retired read committed into a new acceptance")
		}
		synctest.Wait()
		select {
		case <-second:
			t.Fatal("late bytes completed the retry")
		default:
		}
		if !receiver.receiveShelf(peer, id, strings.NewReader("new"), 3, allow) {
			t.Fatal("retry was blocked")
		}
		if got := <-second; !got.ok || got.value.Text != "new" {
			t.Fatal("wrong retry result", got)
		}
		if receiver.info(peer).ShelfWant != "" || len(receiver.ShelfOffers()) != 0 {
			t.Fatal("completed offer still pending")
		}
	})
}

func TestShelfUploadRetryAndLateAcknowledgment(t *testing.T) {
	sender := openFileAgentGeneration(t, t.TempDir(), ShelfGeneration)
	peer := strings.Repeat("a", 64)
	want := func(id string) { sender.observePeer(peer, PeerInfo{Generation: ShelfGeneration, ShelfWant: id}) }
	want("")
	if !sender.QueueShelf(peer, "text", []byte("original")) {
		t.Fatal("queue original")
	}
	original := sender.info(peer).Shelf.ID
	want(original)

	var requests atomic.Int32
	replacement := make(chan string, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempt := requests.Add(1)
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost || r.URL.Path != shelfPath || r.Header.Get("Content-Type") != "application/octet-stream" {
			t.Errorf("unexpected upload %s %s: %v", r.Method, r.URL, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		id := r.Header.Get(shelfHeader)
		if attempt <= 2 && (id != original || string(data) != "original") {
			t.Errorf("attempt %d changed the offer", attempt)
		}
		switch attempt {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			// The old acknowledgment arrives after the user has selected another item.
			want(original)
			if !sender.QueueShelf(peer, "text", []byte("replacement")) {
				t.Error("queue replacement")
				w.WriteHeader(http.StatusConflict)
				return
			}
			replacement <- sender.info(peer).Shelf.ID
			w.WriteHeader(http.StatusNoContent)
		case 3:
			current := sender.info(peer).Shelf
			if current == nil || current.ID != id || id == original || string(data) != "replacement" {
				t.Error("wrong replacement payload or ID")
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected duplicate upload")
			w.WriteHeader(http.StatusConflict)
		}
	}))
	defer server.Close()
	push := func(expected int32) {
		t.Helper()
		sender.exchangeShelf(t.Context(), server.Client(), strings.TrimPrefix(server.URL, "https://"), peer, func() bool { return true })
		if n := requests.Load(); n != expected {
			t.Fatalf("uploads = %d, want %d", n, expected)
		}
	}
	push(1)
	if current := sender.info(peer).Shelf; current == nil || current.ID != original {
		t.Fatal("failed upload consumed offer")
	}
	push(2)
	var next string
	select {
	case next = <-replacement:
	default:
		t.Fatal("missing replacement")
	}
	if current := sender.info(peer).Shelf; current == nil || current.ID != next || next == original {
		t.Fatal("late acknowledgment consumed replacement")
	}
	push(2) // Still requesting the old offer.
	want(next)
	push(3)
	if sender.info(peer).Shelf != nil {
		t.Fatal("successful upload still pending")
	}
	push(3)
}

func BenchmarkReceiveShelfPNG(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < len(img.Pix); i += 4 {
		v := rng.Uint32()
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(v), byte(v>>8), byte(v>>16), 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		b.Fatal(err)
	}
	data := buf.Bytes()
	peer := strings.Repeat("a", 64)
	offer := ShelfOffer{ID: strings.Repeat("b", 32), Kind: "png", Size: len(data)}
	req := &shelfRequest{ShelfPending: ShelfPending{peer, offer}, done: make(chan []byte, 1)}
	m := &Manager{shelf: shelfState{request: req, dismissed: make(map[string]string)}}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		delete(m.shelf.dismissed, peer)
		if !m.receiveShelf(peer, offer.ID, bytes.NewReader(data), int64(len(data)), func() bool { return true }) {
			b.Fatal("PNG rejected")
		}
		if !bytes.Equal(<-req.done, data) {
			b.Fatal("PNG changed")
		}
	}
}
