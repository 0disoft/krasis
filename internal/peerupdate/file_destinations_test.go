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
	"testing/synctest"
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

func TestRecipientsRestartBeforeCompletionReceipt(t *testing.T) {
	ctx := t.Context()
	sendBase, receiveBase, folder := t.TempDir(), t.TempDir(), t.TempDir()
	from := strings.Repeat("a", 64)
	peers := []string{strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)}
	sender := openFileAgentGeneration(t, sendBase, MultiFileGeneration)
	receiver := openFileAgentGeneration(t, receiveBase, FileResumeGeneration)
	allow := func() bool { return true }
	step := func() {
		for _, peer := range peers {
			observeFileQueuePeer(sender, peer, FileResumeGeneration)
		}
		sender.runNextQueuedFile(ctx, func(context.Context, string) bool { return true })
	}
	for _, peer := range peers {
		observeFileQueuePeer(sender, peer, FileResumeGeneration)
	}
	if code := sender.QueueRecipients(ctx, peers, queueSources(t, "selected.txt"), func(string) bool { return true }); code != "ok" {
		t.Fatal(code)
	}
	plan := sender.FileTransfersWithQueue(false).Queue
	if len(plan.Others) != 2 {
		t.Fatalf("missing recipients: %+v", plan)
	}
	firstID := plan.Items[0].ID
	secondID, lastID := plan.Others[0].Items[0].ID, plan.Others[1].Items[0].ID
	if code := sender.EditFileQueue("QUEUE_REMOVE", firstID); code != "ok" {
		t.Fatal(code)
	}
	step()
	step()
	checkActive := func() {
		t.Helper()
		q := sender.FileTransfersWithQueue(false).Queue
		if q.Unavailable || q.ID != plan.Others[0].ID || q.Peer != peers[1] || len(q.Items) != 1 || q.Items[0].ID != secondID || q.Items[0].State != fileQueueActive {
			t.Fatalf("wrong active destination: %+v", q)
		}
		for _, peer := range peers {
			offer := sender.files.frameMode(peer, true, "").Offer
			if peer == peers[1] {
				if offer == nil || offer.ID != secondID {
					t.Fatalf("missing original offer: %+v", offer)
				}
			} else if offer != nil {
				t.Fatalf("unexpected offer for %s: %+v", peer, offer)
			}
		}
	}
	checkActive()
	// Stop both agents after promotion but before the next control exchange.
	exchange := func(accept bool) {
		t.Helper()
		server := httptest.NewTLSServer(receiver.handler(from, allow))
		defer server.Close()
		var pacing filePacing
		poll := func() {
			sender.pollDeviceFiles(ctx, server.Client(), server.Client(), server.URL, peers[1], sender.files.frameMode(peers[1], true, ""), true, &pacing, allow)
			sender.workers.Wait()
		}
		poll()
		if accept {
			if code := receiver.DecideFile(from, secondID, "ACCEPT", folder, allow); code != "ok" {
				t.Fatal(code)
			}
			poll()
		}
	}
	checkSaved := func() {
		t.Helper()
		dst := filepath.Join(folder, receivedDirectory)
		files, err := os.ReadDir(dst)
		if err != nil || len(files) != 1 || files[0].Name() != "selected.txt" {
			t.Fatalf("unexpected saved files: %v, %v", files, err)
		}
		if data, err := os.ReadFile(filepath.Join(dst, "selected.txt")); err != nil || string(data) != "selected.txt" {
			t.Fatalf("wrong contents: %q, %v", data, err)
		}
		history := receiver.FileTransfersWithHistory().History
		if len(history) != 1 || history[0].ID != secondID || history[0].Peer != from || history[0].State != fileDone {
			t.Fatalf("wrong receipt: %+v", history)
		}
	}
	exchange(true)
	checkSaved()
	checkActive()
	if err := sender.Close(); err != nil {
		t.Fatal(err)
	}
	if err := receiver.Close(); err != nil {
		t.Fatal(err)
	}
	sender = openFileAgentGeneration(t, sendBase, MultiFileGeneration)
	receiver = openFileAgentGeneration(t, receiveBase, FileResumeGeneration)
	step()
	checkActive()
	exchange(false)
	checkSaved()
	step()
	step()
	got := sender.FileTransfersWithQueue(false)
	if got.Outgoing == nil || got.Outgoing.Peer != peers[2] || got.Outgoing.ID != lastID || got.Outgoing.State != fileWaiting || got.Queue.ID != plan.Others[1].ID || len(got.Queue.Others) != 2 {
		t.Fatalf("expected third recipient: %+v", got)
	}
	want := map[string]string{firstID: fileCanceled, secondID: fileDone}
	for _, d := range got.Queue.Others {
		if len(d.Items) != 1 || want[d.Items[0].ID] != d.Items[0].State {
			t.Fatalf("lost earlier result: %+v", d)
		}
		delete(want, d.Items[0].ID)
	}
	if len(want) != 0 {
		t.Fatalf("missing results: %v", want)
	}
}

func TestRecipientsWorkerEligibilityDeadline(t *testing.T) {
	for _, mode := range []string{"return before deadline", "offline at deadline"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := openFileAgentGeneration(t, t.TempDir(), MultiFileGeneration)
				first, next := strings.Repeat("a", 64), strings.Repeat("b", 64)
				observeFileQueuePeer(m, first, FileResumeGeneration)
				observeFileQueuePeer(m, next, FileResumeGeneration)
				if code := m.QueueRecipients(t.Context(), []string{first, next}, queueSources(t, "first.txt", "second.txt"), func(string) bool { return true }); code != "ok" {
					t.Fatal(code)
				}
				plan := m.FileTransfersWithQueue(false).Queue
				// Let both observations expire before the worker sees the plan.
				time.Sleep(7 * time.Second)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				go m.RunFileQueue(ctx, func(context.Context, string) bool { return true })
				synctest.Wait()
				time.Sleep(30*time.Second - time.Nanosecond)
				observeFileQueuePeer(m, next, FileResumeGeneration)
				synctest.Wait()
				before := m.FileTransfersWithQueue(false)
				if before.Outgoing != nil || before.Queue.Peer != first || len(before.Queue.Items) != 2 || before.Queue.Items[0].State != fileQueued || before.Queue.Items[1].State != fileQueued {
					t.Fatalf("advanced before the eligibility deadline: %+v", before.Queue)
				}
				if mode == "return before deadline" {
					observeFileQueuePeer(m, first, FileResumeGeneration)
					synctest.Wait()
					v := m.FileTransfersWithQueue(false)
					if v.Outgoing == nil || v.Outgoing.Peer != first || v.Outgoing.ID != plan.Items[0].ID || v.Outgoing.State != fileWaiting {
						t.Fatalf("return did not wake original offer: %+v", v.Outgoing)
					}
					return
				}
				time.Sleep(time.Nanosecond)
				synctest.Wait()
				v := m.FileTransfersWithQueue(false)
				if v.Outgoing == nil || v.Outgoing.Peer != next || v.Outgoing.ID != plan.Others[0].Items[0].ID || v.Outgoing.State != fileWaiting || v.Queue.ID != plan.Others[0].ID {
					t.Fatalf("next recipient did not start at deadline: %+v, %+v", v.Outgoing, v.Queue)
				}
				if len(v.Queue.Others) != 1 || v.Queue.Others[0].Peer != first || len(v.Queue.Others[0].Items) != 2 {
					t.Fatalf("lost expired destination: %+v", v.Queue)
				}
				for i, item := range v.Queue.Others[0].Items {
					if item.ID != plan.Items[i].ID || item.State != fileFailed || item.Code != "unavailable" {
						t.Fatalf("incorrect expiry: %+v", item)
					}
				}
				observeFileQueuePeer(m, first, FileResumeGeneration)
				synctest.Wait()
				if m.files.frameMode(first, true, "").Offer != nil {
					t.Fatal("late observation revived a failed offer")
				}
			})
		})
	}
}
