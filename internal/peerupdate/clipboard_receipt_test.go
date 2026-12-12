package peerupdate

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestImageReceiptRequiresMatchingNativeAck(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	sender, receiver := &Manager{generation: 622}, &Manager{generation: 622}
	for m, peer := range map[*Manager]string{sender: b, receiver: a} {
		m.clipboard.peer = peer
		m.clipboard.imageAllowed = true
		m.clipboard.activeUntil = time.Now().Add(time.Minute)
		m.clipboard.access = ClipboardReady
		m.observePeer(peer, PeerInfo{Protocol: 2, Generation: 622, Clipboard: true})
	}
	send := func() string {
		t.Helper()
		if err := sender.QueueOwnedClipboardImage(t.Context(), b, "dib", imageAdmissionDIB(4, 3)); err != nil {
			t.Fatal(err)
		}
		info := sender.info(b)
		receiver.observePeer(a, info)
		body := sender.clipboardOutgoing(b, info.ClipboardID)
		if err := receiver.receiveClipboardPayload(a, info.ClipboardID, "dib", body.body, func() bool { return true }, true); err != nil {
			t.Fatal(err)
		}
		sender.clipboardSent(b, info.ClipboardID)
		return info.ClipboardID
	}
	check := func(info PeerInfo, want string) {
		t.Helper()
		data, err := json.Marshal(info)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := readPeerInfo(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		sender.observePeer(b, wire)
		_, _, v, _ := sender.DesktopClipboardStatus(time.Now())
		if v.State != want || sender.ClipboardTransferStatus().State != "SENT" {
			t.Fatalf("got %+v, want %s", v, want)
		}
	}
	id := send()
	check(receiver.info(a), "PEER_RECEIVED")
	if _, err := receiver.clipboardIncomingSnapshot(a, strings.Repeat("0", 32), false); err != nil {
		t.Fatal(err)
	}
	check(receiver.info(a), "PEER_RECEIVED")
	if _, err := receiver.clipboardIncomingSnapshot(a, id, false); err != nil {
		t.Fatal(err)
	}
	ready := receiver.info(a)
	check(ready, "PEER_READY")
	if receiver.info(b).ClipboardReceipt != "" {
		t.Fatal("receipt on another route")
	}
	_, _, stale, _ := sender.DesktopClipboardStatus(time.Now().Add(7 * time.Second))
	if stale.State != "SENT" {
		t.Fatal("stale receipt", stale)
	}
	receiver.SetClipboardAccess(receiver.ClipboardAccessTarget(), ClipboardRecovering)
	check(receiver.info(a), "SENT")
	receiver.SetClipboardAccess(receiver.ClipboardAccessTarget(), ClipboardReady)
	second := send()
	check(ready, "SENT")
	if err := receiver.ReportClipboard(a, second, "dib", "apply_failed"); err != nil {
		t.Fatal(err)
	}
	check(receiver.info(a), "FAILED")
	receiver.observePeer(a, PeerInfo{Protocol: 2, Generation: 621})
	if receiver.info(a).ClipboardReceipt != "" {
		t.Fatal("receipt advertised to legacy peer")
	}
}

// Exercise both push and pull through the HTTP handlers with one poll per
// copy. The explicit native ACK here stands in for an OS clipboard write.
func TestFirstClipboardExchangeAfterAccessRecovery(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	left, right := testManager(t), testManager(t)
	for m, peer := range map[*Manager]string{left: b, right: a} {
		m.generation = 622
		if err := m.SetClipboardPeer(peer); err != nil {
			t.Fatal(err)
		}
		if _, err := m.SyncClipboard(peer, nil, ""); err != nil {
			t.Fatal(err)
		}
		m.SetClipboardAccess(m.ClipboardAccessTarget(), ClipboardReady)
		m.observePeer(peer, PeerInfo{Protocol: 2, Generation: 622, Clipboard: true})
	}
	authorized := func() bool { return true }
	server := httptest.NewTLSServer(right.handler(a, authorized))
	defer server.Close()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewNRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	for _, route := range []struct {
		from, to  *Manager
		dest, src string
	}{{left, right, b, a}, {right, left, a, b}} {
		for _, item := range []ClipboardValue{{Format: "png", Data: encoded.Bytes()}, {Text: "same text"}, {Text: "same text"}} {
			target := route.to.ClipboardAccessTarget()
			route.to.SetClipboardAccess(target, ClipboardRecovering)
			route.to.SetClipboardAccess(target, ClipboardReady)
			if _, err := route.from.SyncClipboardPayload(route.dest, &item, ""); err != nil {
				t.Fatal(err)
			}
			left.observePeer(b, right.info(a))
			right.observePeer(a, left.info(b))
			left.pollClipboard(t.Context(), server.Client(), server.Listener.Addr().String(), b, authorized)
			received, err := route.to.SyncClipboardPayload(route.src, nil, "")
			if err != nil || received.ID == "" || received.Format != item.Format || received.Text != item.Text || !bytes.Equal(received.Data, item.Data) {
				t.Fatal("first delivery failed", route.dest, item.Format, err)
			}
			if _, err := route.to.SyncClipboardPayload(route.src, nil, received.ID); err != nil {
				t.Fatal(err)
			}
			route.from.observePeer(route.dest, route.to.info(route.src))
			_, _, transfer, _ := route.from.DesktopClipboardStatus(time.Now())
			if item.Format == "png" && transfer.State != "PEER_READY" {
				t.Fatal(transfer)
			}
		}
	}
}
