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
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Two managers remain alive across connection replacements. No real pair,
// display, clipboard or network interface outside loopback is required.
func TestMonitorSessionSoak(t *testing.T) {
	duration := time.Duration(0)
	if value := os.Getenv("KRASIS_SOAK_DURATION"); value != "" {
		d, err := time.ParseDuration(value)
		if err != nil || d <= 0 || d > 24*time.Hour {
			t.Fatal("expected a positive duration up to 24h")
		}
		duration = d
	}
	sender := openFileAgentGeneration(t, t.TempDir(), 628)
	receiver := openFileAgentGeneration(t, t.TempDir(), 628)
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	allow := func() bool { return true }
	handler := sender.handler(b, allow)
	var interrupt atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/status" && interrupt.Swap(false) {
			panic(http.ErrAbortHandler)
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	client := server.Client()
	client.Timeout = 5 * time.Second
	status := func(drop bool) {
		t.Helper()
		data, err := json.Marshal(receiver.maintenanceStatusInfo(a, false))
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), "POST", server.URL+"/v2/status", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		interrupt.Store(drop)
		ok, failed := receiver.exchangeStatusResult(client, req, a)
		if interrupt.Load() || ok == drop || failed != drop {
			t.Fatalf("status drop=%v ok=%v transportFailure=%v", drop, ok, failed)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 3840, 2160))); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	report := func(n int) {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		t.Logf("elapsed=%v iterations=%d heap_bytes=%d goroutines=%d gc=%d", time.Since(start).Round(time.Millisecond), n, m.HeapAlloc, runtime.NumGoroutine(), m.NumGC)
	}
	report(0)
	for n := 0; ; n++ {
		if n > 0 && (duration == 0 || n%30 == 0) {
			status(true)
		}
		status(false)
		if n%60 == 0 {
			if !sender.QueueShelf(b, "png", buf.Bytes()) {
				t.Fatal("offer")
			}
			status(false)
			pending := receiver.ShelfOffers()
			if len(pending) != 1 {
				t.Fatal("expected one image")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			result := make(chan ClipboardValue, 1)
			go func() { v, _ := receiver.DecideShelf(ctx, a, pending[0].ID, true); result <- v }()
			for receiver.info(a).ShelfWant == "" && ctx.Err() == nil {
				time.Sleep(time.Millisecond)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				receiver.exchangeShelf(ctx, client, strings.TrimPrefix(server.URL, "https://"), a, allow)
			}()
			status(false)
			v := <-result
			<-done
			cancel()
			if v.Format != "png" || !bytes.Equal(buf.Bytes(), v.Data) {
				t.Fatal("4K payload mismatch")
			}
		}
		if n >= 2 && time.Since(start) >= duration {
			report(n + 1)
			return
		}
		if n%300 == 299 {
			report(n + 1)
		}
		if duration > 0 {
			time.Sleep(time.Second)
		}
	}
}
