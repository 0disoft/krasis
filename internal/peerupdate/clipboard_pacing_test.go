package peerupdate

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestClipboardSlicesResumeAndCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		busy := true
		m := Manager{YieldFileTraffic: func() bool { return busy }}
		src := bytes.Repeat([]byte("abc"), clipboardSlice+3)
		r := m.PacedClipboardReader(t.Context(), bytes.NewReader(src), len(src))
		buf := make([]byte, len(src))
		start := time.Now()
		n, err := r.Read(buf)
		if err != nil || n != clipboardSlice || time.Since(start) != 0 {
			t.Fatal(n, err)
		}
		if _, err = io.ReadFull(r, buf[n:2*n]); err != nil || time.Since(start) != 2*time.Millisecond {
			t.Fatal(err, time.Since(start))
		}
		busy = false
		if _, err = io.ReadFull(r, buf[2*n:]); err != nil || !bytes.Equal(src, buf) || time.Since(start) != 2*time.Millisecond {
			t.Fatal("resume changed data or kept sleeping", err)
		}
		busy = true
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r = m.PacedClipboardReader(ctx, bytes.NewReader(src), len(src))
		if _, err = io.ReadFull(r, buf[:n]); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { _, err := r.Read(buf); done <- err }()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}

func TestSustainedPressureKeepsCheckpointProgress(t *testing.T) {
	var p filePacing
	for i, pressure := range []bool{true, true, true, true, true, false, false, true} {
		if got := p.deferChunk(pressure); got != []bool{true, false, true, false, true, false, false, true}[i] {
			t.Fatal(i, got)
		}
	}
}

func TestLargeClipboardPostPacesWithoutPartialPublication(t *testing.T) {
	m := testManager(t)
	m.generation = 672
	peer, id := strings.Repeat("a", 64), strings.Repeat("b", 32)
	if err := m.SetClipboardPeer(peer); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SyncClipboardPayload(peer, nil, ""); err != nil {
		t.Fatal(err)
	}
	data := testClipboardZipBytes(t, "pressure.bin", make([]byte, 4*clipboardSlice))
	m.observePeer(peer, PeerInfo{Generation: 672, Clipboard: true, ClipboardID: id, ClipboardFormat: "files", ClipboardSize: len(data)})
	checks := 0
	m.YieldFileTraffic = func() bool {
		checks++
		if got, err := m.SyncClipboardPayload(peer, nil, ""); err != nil || got.ID != "" {
			t.Fatal("published before completion", err)
		}
		return checks < 3
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/clipboard", bytes.NewReader(data))
	req.Header.Set("Content-Type", clipboardContentType("files"))
	req.Header.Set("X-Krasis-ID", id)
	w := httptest.NewRecorder()
	m.handler(peer, func() bool { return true }).ServeHTTP(w, req)
	got, err := m.SyncClipboardPayload(peer, nil, "")
	if w.Code != 200 || checks != 4 || err != nil || !bytes.Equal(data, got.Data) {
		t.Fatal(w.Code, checks, err, len(got.Data))
	}
}
