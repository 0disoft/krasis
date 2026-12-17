//go:build linux || windows

package peerupdate

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type statusMonitor struct {
	http.ResponseWriter
	rejected *atomic.Int32
}

func (w statusMonitor) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w statusMonitor) WriteHeader(code int) {
	if code == http.StatusTooManyRequests {
		w.rejected.Add(1)
	}
	w.ResponseWriter.WriteHeader(code)
}

func TestManagementLaneProgress(t *testing.T) {
	const bundle = "/v1/bundle"
	const diagnostic = "/v1/diagnostic-transfer"
	for _, blocked := range []string{bundle, diagnostic, fileResumeDataPath} {
		t.Run(strings.TrimPrefix(blocked, "/"), func(t *testing.T) {
			t.Parallel()
			local, remote := openFileAgentGeneration(t, t.TempDir(), 635), openFileAgentGeneration(t, t.TempDir(), 637)
			peer, caller := strings.Repeat("a", 64), strings.Repeat("b", 64)
			allow := func() bool { return true }
			if err := local.Permit(peer, true); err != nil {
				t.Fatal(err)
			}
			local.OpenUI = func(string) string { return "launch_requested" }
			remote.MaintenanceIdle = func(string) bool { time.Sleep(20 * time.Millisecond); return true }
			const report = `{"diagnostic":"test"}`
			var received atomic.Bool
			remote.ReceiveDiagnostic = func(from string, data []byte) (string, error) {
				if from != caller || string(data) != report {
					return "", ErrDenied
				}
				received.Store(true)
				return "received.json", nil
			}
			// Exercise the full archive and receipt path when a real package is supplied.
			archive := os.Getenv("KRASIS_WORKSPACE_UPDATE")
			if archive != "" {
				if err := remote.Prepare(caller, archive); err != nil {
					t.Fatal(err)
				}
			}
			handler := remote.handler(caller, allow)
			var rejected atomic.Int32
			entered, release := make(chan struct{}), make(chan struct{})
			var hold sync.Once
			progress := make(chan string, 64)
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := r.URL.Path
				// Do not offer the prepared archive until the other lane is stalled.
				if path == bundle && blocked != bundle {
					select {
					case <-entered:
					default:
						w.WriteHeader(http.StatusNoContent)
						return
					}
				}
				if path == diagnostic && r.Method != http.MethodPost {
					path = ""
				}
				if path == blocked {
					hold.Do(func() {
						close(entered)
						select {
						case <-release:
						case <-r.Context().Done():
							t.Error("blocked request canceled before release")
						}
					})
				}
				select {
				case <-entered:
					handler.ServeHTTP(statusMonitor{w, &rejected}, r)
					select {
					case progress <- path:
					case <-r.Context().Done():
					}
				default:
					handler.ServeHTTP(statusMonitor{w, &rejected}, r)
				}
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			done := make(chan struct{})
			host, port, _ := net.SplitHostPort(server.Listener.Addr().String())
			n, _ := strconv.Atoi(port)
			go func() {
				defer close(done)
				local.Run(ctx, net.JoinHostPort(host, strconv.Itoa(n-1)), peer, false, server.Client().Transport.(*http.Transport).TLSClientConfig, allow)
			}()
			unblock := sync.OnceFunc(func() { close(release) })
			defer func() { unblock(); cancel(); <-done }()
			folder := t.TempDir()
			source := filepath.Join(t.TempDir(), "data.txt")
			const content = "independent transfer"
			if err := os.WriteFile(source, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			startFile := func() {
				local.observePeer(peer, remote.info(caller))
				if code := local.OfferFile(ctx, peer, source, allow); code != "ok" {
					t.Fatal(code)
				}
			}
			startDiagnostic := func() {
				if err := local.QueueDiagnostic(peer, []byte(report)); err != nil {
					t.Fatal(err)
				}
			}
			if blocked == fileResumeDataPath {
				startFile()
			}
			if blocked == diagnostic {
				startDiagnostic()
			}
			started := false
			seen := map[string]bool{}
			tick := time.NewTicker(20 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					t.Fatalf("no progress while holding %s: %v, update %s/%s", blocked, seen, local.Status().State, remote.Status().State)
				case path := <-progress:
					seen[path] = true
				case <-tick.C:
				}
				if !started {
					select {
					case <-entered:
						started = true

						if blocked != fileResumeDataPath {
							startFile()
						}
						if blocked != diagnostic {
							startDiagnostic()
						}
					default:
					}
				}
				for _, job := range remote.FileTransfers().Incoming {
					if job.State == fileWaiting {
						if code := remote.DecideFile(caller, job.ID, "ACCEPT", folder, allow); code != "ok" {
							t.Fatal(code)
						}
					}
					if job.State == fileDone {
						data, err := os.ReadFile(filepath.Join(job.Directory, job.Name))
						if err != nil || string(data) != content {
							t.Fatalf("received file mismatch: %v", err)
						}
						seen["saved"] = true
					}
				}
				bundleDone := seen[bundle] && (archive == "" || local.Status().State == "READY" && remote.Status().State == "DELIVERED")
				diagDone := seen[diagnostic] && received.Load()
				if seen[appOpenPath] && seen["/v2/status"] &&
					(blocked == bundle || bundleDone) &&
					(blocked == diagnostic || diagDone) &&
					(blocked == fileResumeDataPath || seen["saved"]) {
					unblock()
					if bundleDone && diagDone && seen["saved"] {
						break
					}
				}
			}
			if n := rejected.Load(); n != 0 {
				t.Fatalf("%d HTTP 429 responses", n)
			}
		})
	}
}
