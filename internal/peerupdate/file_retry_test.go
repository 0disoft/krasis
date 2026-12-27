//go:build linux || windows

package peerupdate

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRetrySelectedFiles(t *testing.T) {
	for _, mode := range []string{"restart", "write_failure", "revoked", "mismatch", "wrong_queue", "cancelled", "same_source"} {
		t.Run(mode, func(t *testing.T) {
			base := t.TempDir()
			peers := []string{strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)}
			open := func() *Manager {
				m := openFileAgentGeneration(t, base, MultiFileGeneration)
				for _, peer := range peers {
					observeFileQueuePeer(m, peer, FileResumeGeneration)
				}
				return m
			}
			m := open()
			paths := queueSources(t, "a.txt", "b.txt", "c.txt", "d.txt", "e.txt", "f.txt", "g.txt", "h.txt", "i.txt", "j.txt")
			if code := m.QueueRecipients(t.Context(), peers, paths, func(string) bool { return true }); code != "ok" {
				t.Fatal(code)
			}
			q := m.files.queue
			for _, items := range [][]queuedFile{q.Items, q.Others[0].Items, q.Others[1].Items} {
				for i := range items {
					items[i].Source = nil
					items[i].State = fileDone
				}
			}
			index := 8
			if mode == "same_source" {
				index = 2
			}
			q.Items[2].State = fileFailed
			q.Others[1].Items[index].State = fileExpired
			if !m.files.saveFileQueue(q) {
				t.Fatal("fixture")
			}
			before := m.FileTransfersWithQueue(false).Queue
			targets := []FileRetryTarget{{q.ID, q.Peer, q.Items[2].ID}, {q.Others[1].ID, peers[2], q.Others[1].Items[index].ID}}
			selected := []string{paths[2], paths[8]}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			file := filepath.Join(m.path, fileQueueName)
			switch mode {
			case "write_failure":
				if err := os.Rename(file, file+".bak"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(file, 0700); err != nil {
					t.Fatal(err)
				}
			case "wrong_queue":
				targets[1].Queue = q.ID
			case "mismatch":
				if err := os.WriteFile(paths[index], []byte("changed size"), 0600); err != nil {
					t.Fatal(err)
				}
			case "same_source":
				selected = selected[:1]
			case "cancelled":
				cancel()
			}
			retry := func() (string, map[string]string) {
				return m.RetrySelectedFiles(ctx, targets, selected, func(fp string) func() bool {
					return func() bool { return mode != "revoked" || fp != peers[2] }
				})
			}
			code, skipped := retry()
			if mode == "write_failure" {
				if code != "queue_unavailable" {
					t.Fatal(code)
				}
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(file+".bak", file); err != nil {
					t.Fatal(err)
				}
			}
			after := m.FileTransfersWithQueue(false).Queue
			if mode == "write_failure" || mode == "cancelled" {
				if code == "ok" || !reflect.DeepEqual(after, before) {
					t.Fatal(code, after)
				}
			} else {
				want := map[string]string{"wrong_queue": "stale_offer", "mismatch": "source_changed", "revoked": "peer_unavailable"}[mode]
				if code != "ok" || skipped[targets[1].ID] != want || after.Items[2].State != fileQueued || after.Items[2].ID == targets[0].ID {
					t.Fatal(code, skipped, after)
				}
				if (after.Others[1].Items[index].State == fileQueued) != (want == "") {
					t.Fatal(after)
				}
				if again, _ := retry(); again != "busy" {
					t.Fatal("double submission", again)
				}
			}
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			m = open()
			got := m.FileTransfersWithQueue(false).Queue
			if !reflect.DeepEqual(after, got) {
				t.Fatal("persisted queue differs", after, got)
			}
			if bytes, err := json.Marshal(got); err != nil || strings.Contains(string(bytes), "source\":") || strings.Contains(string(bytes), "path\":") {
				t.Fatal("private selection leaked")
			}
			for i, items := range [][]QueuedFile{got.Items, got.Others[0].Items, got.Others[1].Items} {
				for j, item := range items {
					if i == 0 && j == 2 || i == 2 && j == index {
						continue
					}
					if item.State != fileDone {
						t.Fatal("completed job replayed", i, j)
					}
				}
			}
			if mode == "restart" {
				if again, _ := retry(); again != "busy" {
					t.Fatal(again)
				}
				for i, expected := range []QueuedFile{got.Items[2], got.Others[1].Items[index]} {
					deliverRetry(t, m, peers[i*2], expected)
				}
				final := m.FileTransfersWithQueue(false).Queue
				for _, items := range [][]QueuedFile{final.Items, final.Others[0].Items, final.Others[1].Items} {
					for _, item := range items {
						if item.State != fileDone {
							t.Fatal("incomplete after retry", item)
						}
					}
				}
				if again, _ := retry(); again != "stale_offer" || m.files.queue.busy() {
					t.Fatal("replayed terminal job", again)
				}
			}
		})
	}
}

func deliverRetry(t *testing.T, m *Manager, peer string, expected QueuedFile) {
	t.Helper()
	ctx := t.Context()
	allowed := func(context.Context, string) bool { return true }
	if m.files.queue.next() < 0 {
		m.runNextQueuedFile(ctx, allowed)
	}
	m.runNextQueuedFile(ctx, allowed)
	if out := m.FileTransfers().Outgoing; out == nil || out.ID != expected.ID || out.Peer != peer || out.State != fileWaiting {
		t.Fatal("unexpected retry offer", out)
	}
	receiver := openFileAgentGeneration(t, t.TempDir(), FileResumeGeneration)
	source := strings.Repeat("d", 64)
	yes := func() bool { return true }
	server := httptest.NewTLSServer(receiver.handler(source, yes))
	defer server.Close()
	var pacing filePacing
	poll := func() {
		m.pollDeviceFiles(ctx, server.Client(), server.Client(), server.URL, peer, m.files.frameMode(peer, true, ""), true, &pacing, yes)
		m.workers.Wait()
	}
	poll()
	folder := t.TempDir()
	if code := receiver.DecideFile(source, expected.ID, "ACCEPT", folder, yes); code != "ok" {
		t.Fatal(code)
	}
	poll()
	poll()
	data, err := os.ReadFile(filepath.Join(folder, receivedDirectory, expected.Name))
	if err != nil || string(data) != expected.Name {
		t.Fatal("wrong delivered content", err)
	}
}
