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

	"github.com/0disoft/krasis/internal/peercredentials"
)

func queueSources(t *testing.T, names ...string) []string {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	return paths
}

func observeFileQueuePeer(sender *Manager, recipient string, generation int) {
	sender.observePeer(recipient, PeerInfo{Protocol: 2, Generation: generation,
		Features: PeerCapabilities{DeviceFiles: true, DeviceFileResume: generation >= FileResumeGeneration}})
}

func TestFileQueueOffersOneFileAtATimeToOldAndNewReceivers(t *testing.T) {
	for _, test := range []struct {
		name       string
		generation int
	}{
		{"g600", FileTransferGeneration}, {"g602", FileResumeGeneration},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			sender := openFileAgentGeneration(t, t.TempDir(), FileQueueGeneration)
			receiver := openFileAgentGeneration(t, t.TempDir(), test.generation)
			senderID, receiverID := strings.Repeat("a", 64), strings.Repeat("b", 64)
			authorized := func() bool { return true }
			allowed := func(_ context.Context, peer string) bool { return peer == receiverID }
			server := httptest.NewTLSServer(receiver.handler(senderID, authorized))
			defer server.Close()
			observeFileQueuePeer(sender, receiverID, test.generation)
			paths := queueSources(t, "first.txt", "second.txt", "third.txt")
			if got := sender.QueueFiles(ctx, receiverID, paths, authorized); got != "ok" {
				t.Fatal(got)
			}
			queue := sender.FileTransfersWithQueue(false).Queue
			if sender.FileTransfers().Queue != nil || sender.FileTransfersWithProgress().Queue != nil {
				t.Fatal("the legacy status response changed when the queue was populated")
			}
			if !sender.FilesReadyForMaintenance() {
				t.Fatal("waiting files blocked maintenance")
			}
			if got := sender.QueueFiles(ctx, receiverID, paths, authorized); got != "busy" {
				t.Fatalf("replaced a pending queue: %s", got)
			}
			sender.runNextQueuedFile(ctx, allowed)
			firstID := queue.Items[0].ID
			checkOutgoing := func(want, state string) {
				t.Helper()
				if out := sender.FileTransfersWithQueue(false).Outgoing; out == nil || out.ID != want || out.State != state {
					t.Fatalf("unexpected outgoing job: %+v", out)
				}
			}
			checkOutgoing(firstID, fileWaiting)
			if sender.FilesReadyForMaintenance() {
				t.Fatal("active offer did not fence maintenance")
			}
			sender.runNextQueuedFile(ctx, allowed)
			checkOutgoing(firstID, fileWaiting)
			if got := sender.EditFileQueue("QUEUE_REMOVE", firstID); got != "stale_offer" {
				t.Fatalf("removed active entry: %s", got)
			}
			if got := sender.EditFileQueue("QUEUE_REMOVE", queue.Items[2].ID); got != "ok" {
				t.Fatal(got)
			}
			resumable := test.generation >= FileResumeGeneration
			var pacing filePacing
			poll := func() {
				sender.pollDeviceFiles(ctx, server.Client(), server.Client(), server.URL, receiverID,
					sender.files.frameMode(receiverID, resumable, ""), resumable, &pacing, authorized)
				sender.workers.Wait()
			}
			poll()
			incoming := receiver.FileTransfersWithQueue(false).Incoming
			if len(incoming) != 1 || incoming[0].ID != firstID || incoming[0].State != fileWaiting {
				t.Fatalf("unexpected offers: %+v", incoming)
			}
			folder := t.TempDir()
			if got := receiver.DecideFile(senderID, firstID, "ACCEPT", folder, authorized); got != "ok" {
				t.Fatal(got)
			}
			poll()
			poll() // Receive the completion receipt before the next file is admitted.
			checkOutgoing(firstID, fileDone)
			if data, err := os.ReadFile(filepath.Join(folder, receivedDirectory, "first.txt")); err != nil || string(data) != "first.txt" {
				t.Fatalf("saved file: %q, %v", data, err)
			}
			sender.runNextQueuedFile(ctx, allowed)
			secondID := queue.Items[1].ID
			checkOutgoing(secondID, fileWaiting)
			poll()
			if got := receiver.DecideFile(senderID, secondID, "DECLINE", "", authorized); got != "ok" {
				t.Fatal(got)
			}
			poll()
			sender.runNextQueuedFile(ctx, allowed)
			checkOutgoing(secondID, fileDeclined)
			reopened := sender.FileTransfersWithQueue(true).Queue
			if reopened.Items[0].State != fileDone || reopened.Items[1].State != fileDeclined || reopened.Items[2].State != fileCanceled {
				t.Fatalf("unexpected outcomes: %+v", reopened)
			}
			if data, err := json.Marshal(reopened); err != nil || strings.Contains(string(data), "source") || strings.Contains(string(data), "path") {
				t.Fatalf("queue leaked private paths: %s %v", data, err)
			}
		})
	}
}

func TestFileQueuePauseSurvivesRestartAndAChangedFileDoesNotBlockTheNext(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	peer := strings.Repeat("a", 64)
	authorized := func() bool { return true }
	allowed := func(_ context.Context, _ string) bool { return true }
	paths := queueSources(t, "current.txt", "change.txt", "after.txt")
	before := openFileAgentGeneration(t, base, FileQueueGeneration)
	observeFileQueuePeer(before, peer, FileResumeGeneration)
	if got := before.QueueFiles(ctx, peer, paths, authorized); got != "ok" {
		t.Fatal(got)
	}
	queue := before.FileTransfersWithQueue(false).Queue
	before.runNextQueuedFile(ctx, allowed)
	if got := before.EditFileQueue("QUEUE_PAUSE", queue.ID); got != "ok" {
		t.Fatal(got)
	}
	if before.HoldFilesForMaintenance() {
		t.Fatal("pause interrupted an active offer")
	}
	if got := before.DecideFile(peer, queue.Items[0].ID, "CANCEL", "", authorized); got != "ok" {
		t.Fatal(got)
	}
	if !before.HoldFilesForMaintenance() {
		t.Fatal("paused queue blocked maintenance after current file ended")
	}
	if err := before.Close(); err != nil {
		t.Fatal(err)
	}
	after := openFileAgentGeneration(t, base, FileQueueGeneration)
	observeFileQueuePeer(after, peer, FileResumeGeneration)
	after.runNextQueuedFile(ctx, allowed)
	if status := after.FileTransfersWithQueue(false); status.Outgoing != nil || !status.Queue.Paused || status.Queue.Items[1].State != fileQueued {
		t.Fatalf("lost pause across replacement: %+v", status)
	}
	old, err := os.Stat(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(filepath.Dir(paths[1]), "replacement.txt")
	if err := os.WriteFile(replacement, []byte("CHANGE.TXT"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, paths[1]); err != nil {
		t.Fatal(err)
	}
	if got := after.EditFileQueue("QUEUE_RESUME", queue.ID); got != "ok" {
		t.Fatal(got)
	}
	if !after.HoldFilesForMaintenance() {
		t.Fatal("waiting queue blocked maintenance")
	}
	after.runNextQueuedFile(ctx, allowed)
	if after.FileTransfersWithQueue(false).Outgoing != nil {
		t.Fatal("started an offer during maintenance")
	}
	after.ReleaseFilesForMaintenance()
	after.runNextQueuedFile(ctx, func(context.Context, string) bool { return false })
	if after.FileTransfersWithQueue(false).Outgoing != nil {
		t.Fatal("offered a file after trust was withdrawn")
	}
	after.runNextQueuedFile(ctx, allowed)
	if status := after.FileTransfersWithQueue(false); status.Outgoing != nil || status.Queue.Items[1].State != fileFailed || status.Queue.Items[1].Code != "source_changed" {
		t.Fatalf("offered a changed file: %+v", status)
	}
	after.runNextQueuedFile(ctx, allowed)
	if out := after.FileTransfersWithQueue(false).Outgoing; out == nil || out.ID != queue.Items[2].ID || out.State != fileWaiting {
		t.Fatalf("valid file after failure was not offered: %+v", out)
	}
}

func TestFileQueueRestartDoesNotRepublishTerminalOrUnprovenOffers(t *testing.T) {
	for _, state := range []string{fileQueueActive, fileDone, "interrupted"} {
		t.Run(state, func(t *testing.T) {
			base, ctx := t.TempDir(), t.Context()
			peer := strings.Repeat("a", 64)
			allow := func(context.Context, string) bool { return true }
			first := openFileAgentGeneration(t, base, FileQueueGeneration)
			observeFileQueuePeer(first, peer, FileResumeGeneration)
			if got := first.QueueFiles(ctx, peer, queueSources(t, "current.txt", "remaining.txt"), func() bool { return true }); got != "ok" {
				t.Fatal(got)
			}
			id := first.FileTransfersWithQueue(false).Queue.Items[0].ID
			if state == "interrupted" {
				first.files.mu.Lock()
				code := first.files.claimQueueFile(peer, id)
				first.files.mu.Unlock()
				if code != "ok" {
					t.Fatal(code)
				}
			} else {
				first.runNextQueuedFile(ctx, allow)
				if state == fileDone {
					first.files.mu.Lock()
					first.files.finishQueueFile(id, fileDone, "") // Crash after persisting result, before unlinking the send checkpoint.
					first.files.mu.Unlock()
				}
			}
			if err := first.Close(); err != nil {
				t.Fatal(err)
			}
			second := openFileAgentGeneration(t, base, FileQueueGeneration)
			status := second.FileTransfersWithQueue(false)
			frame := second.files.frameMode(peer, true, "")
			switch state {
			case fileQueueActive:
				if status.Queue.Items[0].State != fileQueueActive || frame.Offer == nil || frame.Offer.ID != id {
					t.Fatalf("original checkpoint was not restored: %+v %+v", status, frame)
				}
			case fileDone:
				if status.Queue.Items[0].State != fileDone || frame.Offer != nil {
					t.Fatalf("terminal offer was restored: %+v %+v", status, frame)
				}
			default:
				if status.Queue.Items[0].State != fileFailed || status.Queue.Items[0].Code != "interrupted" || frame.Offer != nil {
					t.Fatalf("interrupted offer was published: %+v %+v", status, frame)
				}
			}
		})
	}
}

func TestFileQueueRecoversCompletedItemAfterQueueWriteFailure(t *testing.T) {
	for _, mode := range []string{"running", "restarted"} {
		t.Run(mode, func(t *testing.T) {
			base, folder := t.TempDir(), t.TempDir()
			sender := openFileAgentGeneration(t, base, FileQueueGeneration)
			receiver := openFileAgent(t, t.TempDir())
			senderID, receiverID := strings.Repeat("a", 64), strings.Repeat("b", 64)
			authorized := func() bool { return true }
			allowed := func(_ context.Context, peer string) bool { return peer == receiverID }
			observeFileQueuePeer(sender, receiverID, FileResumeGeneration)
			paths := queueSources(t, "saved.txt", "next.txt")
			if code := sender.QueueFiles(t.Context(), receiverID, paths, authorized); code != "ok" {
				t.Fatal(code)
			}
			queue := sender.FileTransfersWithQueue(false).Queue
			sender.runNextQueuedFile(t.Context(), allowed)

			server := httptest.NewTLSServer(receiver.handler(senderID, authorized))
			defer server.Close()
			var pacing filePacing
			poll := func() {
				t.Helper()
				waitForChunkPacing(sender, receiver)
				sender.pollDeviceFiles(t.Context(), server.Client(), server.Client(), server.URL, receiverID,
					sender.files.frameMode(receiverID, true, ""), true, &pacing, authorized)
				sender.workers.Wait()
			}
			poll()
			if code := receiver.DecideFile(senderID, queue.Items[0].ID, "ACCEPT", folder, authorized); code != "ok" {
				t.Fatal(code)
			}
			poll()
			dst := filepath.Join(folder, receivedDirectory)
			if data, err := os.ReadFile(filepath.Join(dst, "saved.txt")); err != nil || string(data) != "saved.txt" {
				t.Fatalf("receiver did not commit the file: %q, %v", data, err)
			}

			queuePath := filepath.Join(sender.path, fileQueueName)
			backup := queuePath + ".backup"
			if err := os.Rename(queuePath, backup); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(queuePath, 0700); err != nil {
				t.Fatal(err)
			}
			poll() // The receiver's completion arrives while the queue cannot be replaced.
			sender.runNextQueuedFile(t.Context(), allowed)
			if got := sender.FileTransfersWithQueue(false).Queue; !got.Unavailable ||
				got.Items[0].State != fileDone || got.Items[1].State != fileQueued {
				t.Fatalf("queue lost the observed completion or advanced during the failure: %+v", got)
			}
			if err := os.Remove(queuePath); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(backup, queuePath); err != nil {
				t.Fatal(err)
			}

			if mode == "restarted" {
				if err := sender.Close(); err != nil {
					t.Fatal(err)
				}
				sender = openFileAgentGeneration(t, base, FileQueueGeneration)
				observeFileQueuePeer(sender, receiverID, FileResumeGeneration)
				poll() // Reconcile the original transfer with the receiver's saved receipt.
			}
			sender.runNextQueuedFile(t.Context(), allowed)
			status := sender.FileTransfersWithQueue(false)
			if status.Queue.Unavailable || status.Queue.Items[0].State != fileDone ||
				status.Outgoing == nil || status.Outgoing.ID != queue.Items[1].ID {
				t.Fatalf("queue did not reconcile the completion and advance: queue=%+v, outgoing=%+v", status.Queue, status.Outgoing)
			}
			if entries, err := os.ReadDir(dst); err != nil || len(entries) != 1 {
				t.Fatalf("reconciliation wrote another file: %v, %v", entries, err)
			}
		})
	}
}

func TestCorruptQueueRemainsUntouchedAndDoesNotDisableSingleFiles(t *testing.T) {
	base := t.TempDir()
	old := openFileAgentGeneration(t, base, FileQueueGeneration)
	file := filepath.Join(old.path, fileQueueName)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("damaged queue"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := peercredentials.ProtectSecurityFile(file); err != nil {
		t.Fatal(err)
	}
	current := openFileAgentGeneration(t, base, FileQueueGeneration)
	peer := strings.Repeat("b", 64)
	observeFileQueuePeer(current, peer, FileResumeGeneration)
	paths := queueSources(t, "test.txt")
	allow := func() bool { return true }
	if got := current.QueueFiles(t.Context(), peer, paths, allow); got != "queue_unavailable" {
		t.Fatal(got)
	}
	if got := current.OfferFile(t.Context(), peer, paths[0], allow); got != "ok" {
		t.Fatal(got)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "damaged queue" {
		t.Fatalf("queue was overwritten: %q %v", data, err)
	}
}

func TestFileQueueNext(t *testing.T) {
	sender := openFileAgentGeneration(t, t.TempDir(), FileQueueGeneration)
	peer := strings.Repeat("c", 64)
	observeFileQueuePeer(sender, peer, FileTransferGeneration)
	paths := queueSources(t, "a.txt", "b.txt", "c.txt", "d.txt")
	if code := sender.QueueFiles(t.Context(), peer, paths, func() bool { return true }); code != "ok" {
		t.Fatal(code)
	}
	ids := sender.FileTransfersWithQueue(false).Queue.Items
	for _, op := range []struct{ action, id, want string }{
		{"QUEUE_REMOVE", ids[1].ID, "ok"}, {"QUEUE_NEXT", ids[1].ID, "stale_offer"}, {"QUEUE_NEXT", ids[3].ID, "ok"}, {"QUEUE_NEXT", ids[3].ID, "ok"},
	} {
		if got := sender.EditFileQueue(op.action, op.id); got != op.want {
			t.Fatal(got)
		}
	}
	result := sender.FileTransfersWithQueue(false).Queue.Items
	for i, k := range []int{3, 1, 0, 2} {
		if result[i].ID != ids[k].ID {
			t.Fatal(result)
		}
	}
}

func TestRetryQueueRequiresFreshSelection(t *testing.T) {
	m := openFileAgentGeneration(t, t.TempDir(), FileQueueGeneration)
	peer := strings.Repeat("b", 64)
	observeFileQueuePeer(m, peer, FileTransferGeneration)
	paths := queueSources(t, "first", "second")
	allow := func() bool { return true }
	if code := m.QueueFiles(t.Context(), peer, paths, allow); code != "ok" {
		t.Fatal(code)
	}
	f := &m.files
	id := f.queue.Items[0].ID
	if f.claimQueueFile(peer, id) != "ok" || !f.finishQueueFile(id, fileFailed, "source_changed") {
		t.Fatal("setup")
	}
	retry := func(path string) string { return m.RetryQueuedFile(t.Context(), peer, id, path, allow) }
	if retry(paths[0]) != "busy" {
		t.Fatal("overrode active queue")
	}
	second := f.queue.Items[1].ID
	if f.claimQueueFile(peer, second) != "ok" || !f.finishQueueFile(second, fileDone, "") {
		t.Fatal("setup")
	}
	if retry(paths[1]) != "source_changed" || retry(paths[0]) != "ok" || retry(paths[0]) != "busy" {
		t.Fatal("retry gating")
	}
	if f.queue.Items[0].ID == id || f.queue.Items[1].State != fileDone || f.queue.Items[1].Source != nil {
		t.Fatal("completed file replayed")
	}
}

func TestRetryQueueDistinguishesEmptyFromUnknownSize(t *testing.T) {
	for _, tc := range []struct {
		name, code string
	}{
		{"empty", "source_changed"},
		{"missing", "invalid_file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := openFileAgentGeneration(t, t.TempDir(), FileQueueGeneration)
			peer := strings.Repeat("b", 64)
			observeFileQueuePeer(m, peer, FileTransferGeneration)
			path := filepath.Join(t.TempDir(), "item.txt")
			write := func(data string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "empty" {
				write("")
			}
			allow := func() bool { return true }
			if code := m.QueueFiles(t.Context(), peer, []string{path}, allow); code != "ok" {
				t.Fatal(code)
			}
			write("changed")
			m.runNextQueuedFile(t.Context(), func(context.Context, string) bool { return true })
			item := m.FileTransfersWithQueue(false).Queue.Items[0]
			if item.State != fileFailed || item.Code != tc.code || item.Bytes != 0 {
				t.Fatal(item)
			}
			retry := func() string { return m.RetryQueuedFile(t.Context(), peer, item.ID, path, allow) }
			if tc.name == "empty" {
				if code := retry(); code != "source_changed" {
					t.Fatalf("changed size accepted for empty source: %s", code)
				}
				if got := m.FileTransfersWithQueue(false).Queue.Items[0]; got != item {
					t.Fatalf("rejected retry changed original entry: %+v", got)
				}
				write("")
			}
			if code := retry(); code != "ok" {
				t.Fatal(code)
			}
		})
	}
}

func TestFileQueueRetriesTerminalWriteBeforeNextOffer(t *testing.T) {
	for _, state := range []string{fileCanceled, fileDeclined} {
		t.Run(state, func(t *testing.T) {
			sender := openFileAgentGeneration(t, t.TempDir(), MultiFileGeneration)
			peer := strings.Repeat("b", 64)
			observeFileQueuePeer(sender, peer, FileResumeGeneration)
			authorized := func() bool { return true }
			step := func() {
				sender.runNextQueuedFile(t.Context(), func(_ context.Context, fp string) bool { return fp == peer })
			}
			if code := sender.QueueFiles(t.Context(), peer, queueSources(t, "first.txt", "second.txt"), authorized); code != "ok" {
				t.Fatal(code)
			}
			step()
			queue := sender.FileTransfersWithQueue(false).Queue
			id := queue.Items[0].ID
			path := filepath.Join(sender.path, fileQueueName)
			if err := os.Rename(path, path+".bak"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			if state == fileCanceled {
				if code := sender.DecideFile(peer, id, "CANCEL", "", authorized); code != "ok" {
					t.Fatal(code)
				}
			} else {
				sender.files.updateFromPeerMode(peer, fileFrame{Receipt: &fileReceipt{ID: id, State: state}}, true)
			}
			step()
			stalled := sender.FileTransfersWithQueue(false)
			if !stalled.Queue.Unavailable || stalled.Queue.Items[0].State != state || stalled.Queue.Items[1].State != fileQueued || stalled.Outgoing == nil || stalled.Outgoing.ID != id {
				t.Fatalf("advanced before persistence: %+v", stalled.Queue)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(path+".bak", path); err != nil {
				t.Fatal(err)
			}
			step()
			got := sender.FileTransfersWithQueue(false)
			if got.Queue.Unavailable || got.Outgoing == nil || got.Outgoing.ID != queue.Items[1].ID {
				t.Fatalf("queue did not resume after storage recovered: %+v", got.Queue)
			}
			disk, err := readFileQueue(sender.files.history.directory)
			if err != nil || disk.Items[0].State != state || disk.Items[0].ID != id || disk.Items[1].State != fileQueueActive {
				t.Fatalf("persisted queue: %+v, %v", disk, err)
			}
		})
	}
}

func TestFileQueueRetriesBeforePublishingOffer(t *testing.T) {
	for _, stage := range []string{"claim", "recipient"} {
		t.Run(stage, func(t *testing.T) {
			m := openFileAgentGeneration(t, t.TempDir(), MultiFileGeneration)
			peers := []string{strings.Repeat("a", 64), strings.Repeat("b", 64)}
			for _, peer := range peers {
				observeFileQueuePeer(m, peer, FileResumeGeneration)
			}
			if code := m.QueueRecipients(t.Context(), peers, queueSources(t, "send.txt"), func(string) bool { return true }); code != "ok" {
				t.Fatal(code)
			}
			q := m.FileTransfersWithQueue(false).Queue
			wantPeer, wantID := q.Peer, q.Items[0].ID
			if stage == "recipient" {
				if code := m.EditFileQueue("QUEUE_REMOVE", wantID); code != "ok" {
					t.Fatal(code)
				}
				wantPeer, wantID = q.Others[0].Peer, q.Others[0].Items[0].ID
			}
			path := filepath.Join(m.path, fileQueueName)
			if err := os.Rename(path, path+".bak"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			step := func() { m.runNextQueuedFile(t.Context(), func(context.Context, string) bool { return true }) }
			step()
			step()
			if v := m.FileTransfersWithQueue(false); !v.Queue.Unavailable || v.Outgoing != nil {
				t.Fatalf("published before persistence: %+v", v)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(path+".bak", path); err != nil {
				t.Fatal(err)
			}
			step()
			step()
			got := m.FileTransfersWithQueue(false)
			if got.Queue.Unavailable || got.Outgoing == nil || got.Outgoing.Peer != wantPeer || got.Outgoing.ID != wantID || got.Outgoing.State != fileWaiting {
				t.Fatalf("did not resume original offer: %+v", got)
			}
			disk, err := readFileQueue(m.files.history.directory)
			if err != nil || disk.Peer != wantPeer || disk.Items[0].ID != wantID || disk.Items[0].State != fileQueueActive {
				t.Fatalf("persisted claim: %+v, %v", disk, err)
			}
		})
	}
}

func TestQueuedPathPreservesParentDirectoryAcrossJSON(t *testing.T) {
	base := t.TempDir()
	bad := filepath.Join(base, "dir\xff", "file.txt")
	good := filepath.Join(base, "dir�", "file.txt")
	if ValidQueuedFilePath(bad) || !ValidQueuedFilePath(good) {
		t.Fatal("queued paths must distinguish malformed UTF-8 from a literal replacement character")
	}
}
