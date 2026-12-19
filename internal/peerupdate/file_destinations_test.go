//go:build linux || windows

package peerupdate

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecipientsSequentialApprovalAndTargetedRetry(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	sender := openFileAgentGeneration(t, base, MultiFileGeneration)
	from := strings.Repeat("a", 64)
	peers := []string{strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)}
	paths := queueSources(t, "selected.txt")
	yes := func() bool { return true }
	allow := func(_ context.Context, _ string) bool { return true }
	for _, id := range peers {
		observeFileQueuePeer(sender, id, FileResumeGeneration)
	}
	if code := sender.QueueRecipients(ctx, peers, paths, func(p string) bool { return p != peers[1] }); code != "unavailable" {
		t.Fatal(code)
	}
	if code := sender.QueueRecipients(ctx, peers, paths, func(string) bool { return true }); code != "ok" {
		t.Fatal(code)
	}
	q := sender.FileTransfersWithQueue(false).Queue
	if len(q.Others) != 2 || q.MaxRecipients != MaxFileRecipients {
		t.Fatal(q)
	}
	if b, err := json.Marshal(q); err != nil || strings.Contains(string(b), "source") || strings.Contains(string(b), "path") {
		t.Fatal("unexpected queue payload")
	}
	if sender.EditFileQueue("QUEUE_PAUSE", q.ID) != "ok" {
		t.Fatal("pause")
	}
	if err := sender.Close(); err != nil {
		t.Fatal(err)
	}
	sender = openFileAgentGeneration(t, base, MultiFileGeneration)
	for _, id := range peers {
		observeFileQueuePeer(sender, id, FileResumeGeneration)
	}
	sender.runNextQueuedFile(ctx, allow)
	if !sender.FileTransfersWithQueue(false).Queue.Paused || sender.FileTransfers().Outgoing != nil {
		t.Fatal("paused plan restarted")
	}
	if sender.EditFileQueue("QUEUE_RESUME", q.ID) != "ok" {
		t.Fatal("resume")
	}
	// Lose the first peer before publication. No source is retained for retry.
	start := time.Now()
	sender.files.unavailableDestination(sender.files.queue, start)
	sender.files.unavailableDestination(sender.files.queue, start.Add(30*time.Second))
	sender.runNextQueuedFile(ctx, allow)
	deliver := func(peer, id, decision string) {
		t.Helper()
		dest := openFileAgentGeneration(t, t.TempDir(), FileResumeGeneration)
		server := httptest.NewTLSServer(dest.handler(from, yes))
		defer server.Close()
		var pacing filePacing
		poll := func() {
			sender.pollDeviceFiles(ctx, server.Client(), server.Client(), server.URL, peer, sender.files.frameMode(peer, true, ""), true, &pacing, yes)
			sender.workers.Wait()
		}
		sender.runNextQueuedFile(ctx, allow)
		sender.runNextQueuedFile(ctx, allow)
		if o := sender.FileTransfers().Outgoing; o == nil || o.Peer != peer || o.ID != id || o.State != fileWaiting {
			t.Fatal(o)
		}
		poll()
		folder := ""
		if decision == "ACCEPT" {
			folder = t.TempDir()
		}
		if got := dest.DecideFile(from, id, decision, folder, yes); got != "ok" {
			t.Fatal(got)
		}
		poll()
		poll()
		if folder != "" {
			b, err := os.ReadFile(filepath.Join(folder, receivedDirectory, "selected.txt"))
			if err != nil || string(b) != "selected.txt" {
				t.Fatal(err)
			}
		}
	}
	deliver(peers[1], q.Others[0].Items[0].ID, "DECLINE")
	sender.runNextQueuedFile(ctx, allow)
	deliver(peers[2], q.Others[1].Items[0].ID, "ACCEPT")
	if got := sender.RetryQueuedFile(ctx, peers[2], q.Items[0].ID, paths[0], yes); got != "stale_offer" {
		t.Fatal(got)
	}
	if got := sender.RetryQueuedFile(ctx, peers[0], q.Items[0].ID, paths[0], yes); got != "ok" {
		t.Fatal(got)
	}
	next := sender.FileTransfersWithQueue(false).Queue
	if next.Peer != peers[0] || next.Items[0].ID == q.Items[0].ID {
		t.Fatal(next)
	}
	deliver(peers[0], next.Items[0].ID, "ACCEPT")
	result := sender.FileTransfersWithQueue(false).Queue
	if result.Items[0].State != fileDone {
		t.Fatal(result)
	}
	for _, d := range result.Others {
		if d.Peer == peers[1] && d.Items[0].State != fileDeclined || d.Peer == peers[2] && d.Items[0].State != fileDone {
			t.Fatal(d)
		}
	}
}

func TestRecipientsRemoveFutureFileAndRespectLimits(t *testing.T) {
	ctx := t.Context()
	m := openFileAgentGeneration(t, t.TempDir(), MultiFileGeneration)
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, id := range []string{a, b} {
		observeFileQueuePeer(m, id, FileResumeGeneration)
	}
	paths := queueSources(t, "one", "two")
	allow := func(string) bool { return true }
	if m.QueueRecipients(ctx, []string{a, a}, paths, allow) != "invalid_request" {
		t.Fatal("duplicate")
	}
	if m.QueueRecipients(ctx, []string{a, b}, make([]string, 51), allow) != "queue_full" {
		t.Fatal("file limit")
	}
	if m.QueueRecipients(ctx, []string{a, b}, paths, allow) != "ok" {
		t.Fatal("queue")
	}
	q := m.FileTransfersWithQueue(false).Queue
	if m.EditFileQueue("QUEUE_REMOVE", q.Others[0].Items[0].ID) != "ok" {
		t.Fatal("remove")
	}
	q = m.FileTransfersWithQueue(false).Queue
	if q.Items[0].State != fileQueued || q.Others[0].Items[0].State != fileCanceled || q.Others[0].Items[1].State != fileQueued {
		t.Fatal(q)
	}
}

func TestRecipientsSeparateBatchDecisions(t *testing.T) {
	ctx := t.Context()
	sender := openFileAgentGeneration(t, t.TempDir(), MultiFileGeneration)
	from := strings.Repeat("a", 64)
	a, b := strings.Repeat("b", 64), strings.Repeat("c", 64)
	for _, peer := range []string{a, b} {
		observeLarge(sender, peer)
	}
	allow := func(context.Context, string) bool { return true }
	yes := func() bool { return true }
	if got := sender.QueueRecipients(ctx, []string{a, b}, queueSources(t, "one", "two"), func(string) bool { return true }); got != "ok" {
		t.Fatal(got)
	}
	var firstReview string
	for _, peer := range []string{a, b} {
		receiver := openFileAgentGeneration(t, t.TempDir(), MultiFileGeneration)
		observeLarge(receiver, from)
		server := httptest.NewTLSServer(receiver.handler(from, yes))
		defer server.Close()
		var pacing filePacing
		poll := func() {
			sender.pollDeviceFiles(ctx, server.Client(), server.Client(), server.URL, peer, sender.files.fileFrameWire(peer, true, true, "", ""), true, &pacing, yes)
			sender.workers.Wait()
		}
		sender.runNextQueuedFile(ctx, allow)
		poll()
		batch := receiver.FileTransfersWithBatch(true).Batch
		if batch == nil || batch.State != fileWaiting || len(batch.Files) != 2 || batch.ID == firstReview {
			t.Fatal("independent review missing", batch)
		}
		if peer == a {
			firstReview = batch.ID
			if code := receiver.DecideFileBatch(from, batch.ID, "BATCH_DECLINE", "", yes); code != "ok" {
				t.Fatal(code)
			}
			poll()
			sender.runNextQueuedFile(ctx, allow)
			sender.runNextQueuedFile(ctx, allow)
			continue
		}
		if got := receiver.DecideFileBatch(from, firstReview, "BATCH_ACCEPT", t.TempDir(), yes); got != "stale_offer" {
			t.Fatal(got)
		}
		folder := t.TempDir()
		if code := receiver.DecideFileBatch(from, batch.ID, "BATCH_ACCEPT", folder, yes); code != "ok" {
			t.Fatal(code)
		}
		poll()
		for _, name := range []string{"one", "two"} {
			sender.runNextQueuedFile(ctx, allow)
			waitForChunkPacing(sender, receiver)
			poll()
			poll()
			data, err := os.ReadFile(filepath.Join(folder, receivedDirectory, name))
			if err != nil || string(data) != name {
				t.Fatal(name, err)
			}
		}
	}
	q := sender.FileTransfersWithBatch(false).Queue
	if q.Peer != b || len(q.Others) != 1 || q.Others[0].Peer != a {
		t.Fatal(q)
	}
	for i, item := range q.Items {
		if item.State != fileDone || q.Others[0].Items[i].State != fileDeclined {
			t.Fatal(q)
		}
	}
}

func TestRecipientsLimitsAndLegacyIsolation(t *testing.T) {
	m := openFileAgentGeneration(t, t.TempDir(), MultiFileGeneration)
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	observeFileQueuePeer(m, a, FileResumeGeneration)
	observeLarge(m, b)
	paths := queueSources(t, "large.bin")
	if err := os.Truncate(paths[0], MaxDeviceFileBytes); err != nil {
		t.Fatal(err)
	}
	if code := m.QueueRecipients(t.Context(), []string{a, b}, paths, func(string) bool { return true }); code != "ok" {
		t.Fatal(code)
	}
	q := m.FileTransfersWithQueue(false).Queue
	if q.Items[0].State != fileFailed || q.Items[0].Code != "file_too_large" || q.Others[0].Items[0].State != fileQueued || q.Others[0].Items[0].Bytes != MaxDeviceFileBytes {
		t.Fatal(q)
	}
}
