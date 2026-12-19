//go:build linux || windows

package peerupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func observeBatchPeer(m *Manager, peer string, generation int) {
	m.observePeer(peer, PeerInfo{Protocol: 2, Generation: generation, Features: PeerCapabilities{
		DeviceFiles: true, DeviceFileResume: true, DeviceFileBatch: generation >= FileBatchGeneration,
	}})
}

func TestFileBatchAcceptsOnceResumesAndSkipsChangedSource(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	sendBase, receiveBase := t.TempDir(), t.TempDir()
	sender := openFileAgentGeneration(t, sendBase, FileBatchGeneration)
	receiver := openFileAgentGeneration(t, receiveBase, FileBatchGeneration)
	senderID, receiverID := strings.Repeat("c", 64), strings.Repeat("d", 64)
	authorized := func() bool { return true }
	allowed := func(_ context.Context, peer string) bool { return peer == receiverID }
	observe := func() {
		observeBatchPeer(sender, receiverID, FileBatchGeneration)
		observeBatchPeer(receiver, senderID, FileBatchGeneration)
	}
	observe()

	paths := queueSources(t, "first.bin", "change.txt", "last.txt")
	first := append(bytes.Repeat([]byte{19}, fileChunkSize), []byte("tail after reconnect")...)
	if err := os.WriteFile(paths[0], first, 0600); err != nil {
		t.Fatal(err)
	}
	if code := sender.QueueFiles(ctx, receiverID, paths, authorized); code != "ok" {
		t.Fatal(code)
	}
	queue := sender.FileTransfersWithBatch(false).Queue
	sender.runNextQueuedFile(ctx, allowed)
	sender.runNextQueuedFile(ctx, allowed)
	if sender.FileTransfers().Outgoing != nil || !sender.FilesReadyForMaintenance() {
		t.Fatal("pending batch spooled a file or blocked maintenance")
	}

	var liveReceiver atomic.Pointer[Manager]
	liveReceiver.Store(receiver)
	var dropChunk atomic.Bool
	offsets := make(chan string, 16)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == fileResumeDataPath {
			offsets <- r.Header.Get(fileOffsetHeader)
			if dropChunk.Swap(false) {
				panic(http.ErrAbortHandler)
			}
		}
		liveReceiver.Load().handler(senderID, authorized).ServeHTTP(w, r)
	}))
	defer server.Close()
	client := server.Client()
	client.Transport.(*http.Transport).DisableKeepAlives = true
	var pacing filePacing
	poll := func() {
		t.Helper()
		waitForChunkPacing(sender, receiver)
		observe()
		sender.pollDeviceFiles(ctx, client, client, server.URL, receiverID,
			sender.files.fileFrameWire(receiverID, true, true, "", ""), true, &pacing, authorized)
		sender.workers.Wait()
	}
	expectChunk := func(offset int64) {
		t.Helper()
		select {
		case received := <-offsets:
			if received != strconv.FormatInt(offset, 10) {
				t.Fatalf("chunk offset = %s, want %d", received, offset)
			}
		default:
			t.Fatalf("no chunk at offset %d", offset)
		}
	}
	expectOffset := func(want int64) {
		t.Helper()
		incoming := receiver.FileTransfersWithBatch(true).Incoming
		if len(incoming) != 1 || incoming[0].Verified == nil || *incoming[0].Verified != want {
			t.Fatalf("receiver = %+v, want verified %d", incoming, want)
		}
	}

	poll()
	view := receiver.FileTransfersWithBatch(true)
	batch := view.Batch
	if batch == nil || batch.State != fileWaiting || batch.Peer != senderID || batch.ID == queue.ID ||
		len(batch.Files) != 3 || batch.Files[0].ID != queue.Items[0].ID || batch.Bytes != int64(len(first)+len("change.txt")+len("last.txt")) {
		t.Fatalf("review did not include the entire manifest: %+v", batch)
	}
	if receiver.FileTransfersWithQueue(true).Batch != nil || len(view.Incoming) != 0 {
		t.Fatal("approval leaked into legacy status or individual file offers")
	}
	folder := t.TempDir()
	if code := receiver.DecideFileBatch(receiverID, batch.ID, "BATCH_ACCEPT", folder, authorized); code != "stale_offer" {
		t.Fatalf("another peer took the batch: %s", code)
	}
	if code := receiver.DecideFileBatch(senderID, batch.ID, "BATCH_ACCEPT", folder, authorized); code != "ok" {
		t.Fatal(code)
	}
	poll() // Transfer the one batch acceptance to the sender.
	sender.runNextQueuedFile(ctx, allowed)

	poll()
	expectChunk(0)
	expectOffset(fileChunkSize)
	dropChunk.Store(true)
	poll()
	expectChunk(fileChunkSize)
	expectOffset(fileChunkSize)
	savedFolder := filepath.Join(folder, receivedDirectory)
	if _, err := os.Stat(filepath.Join(savedFolder, "first.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partially received file was visible: %v", err)
	}

	if err := sender.Close(); err != nil {
		t.Fatal(err)
	}
	if err := receiver.Close(); err != nil {
		t.Fatal(err)
	}
	sender = openFileAgentGeneration(t, sendBase, FileBatchGeneration)
	receiver = openFileAgentGeneration(t, receiveBase, FileBatchGeneration)
	liveReceiver.Store(receiver)
	poll()
	expectChunk(fileChunkSize)
	poll()
	if out := sender.FileTransfers().Outgoing; out == nil || out.State != fileDone || out.ID != queue.Items[0].ID {
		t.Fatalf("first item did not resume with the original identity: %+v", out)
	}

	// Even preserved size, file identity and mtime cannot make different
	// contents pass the previously approved manifest hash.
	info, err := os.Stat(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths[1], bytes.Repeat([]byte("X"), int(info.Size())), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(paths[1], info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	sender.runNextQueuedFile(ctx, allowed)
	sender.runNextQueuedFile(ctx, allowed)
	poll()
	expectChunk(0)
	poll()
	poll() // Convey batch completion after the last file receipt.
	final := sender.FileTransfersWithBatch(true).Queue.Items
	if final[0].State != fileDone || final[1].State != fileFailed || final[1].Code != "source_changed" || final[2].State != fileDone {
		t.Fatalf("unexpected queue results: %+v", final)
	}
	if receiver.FileTransfersWithBatch(true).Batch != nil {
		t.Fatal("completed batch still asks for consent")
	}
	for name, expected := range map[string][]byte{"first.bin": first, "last.txt": []byte("last.txt")} {
		got, err := os.ReadFile(filepath.Join(savedFolder, name))
		if err != nil || !bytes.Equal(got, expected) {
			t.Fatalf("%s differs from the approved source: %v", name, err)
		}
	}
	files, err := os.ReadDir(savedFolder)
	if err != nil || len(files) != 2 {
		t.Fatalf("expected exactly two completed files: %v, %v", files, err)
	}
}

func TestFileBatchRejectsUnapprovedAndChangedMetadata(t *testing.T) {
	receiver := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
	peer := strings.Repeat("a", 64)
	authorized := func() bool { return true }
	data := func(id, name string) FileOffer {
		return FileOffer{ID: strings.Repeat(id, 32), Name: name, Bytes: 5, SHA256: strings.Repeat("b", 64)}
	}
	one, two := data("1", "one.txt"), data("2", "two.txt")
	manifest := fileBatchOffer{fileManifest: fileManifest{ID: strings.Repeat("3", 32), Files: []FileOffer{one, two}}}
	frame := fileFrame{Batch: &manifest, BatchFile: manifest.ID, Offer: &one}
	body, err := json.Marshal(frame)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readFileFrameMode(bytes.NewReader(body), true); err == nil {
		t.Fatal("legacy file framing accepted a batch")
	}
	if parsed, err := readFileFrameWire(bytes.NewReader(body), true, true); err != nil || parsed.Batch == nil || !parsed.Batch.fileManifest.equal(manifest.fileManifest) {
		t.Fatalf("batch did not round-trip: %+v, %v", parsed, err)
	}
	receiver.files.updateFromPeerWire(peer, frame, true, true, authorized)
	if len(receiver.FileTransfersWithBatch(true).Incoming) != 0 {
		t.Fatal("unapproved manifest opened a receive job")
	}
	review := receiver.FileTransfersWithBatch(true).Batch
	if review == nil {
		t.Fatal("missing local review")
	}
	if code := receiver.DecideFileBatch(peer, review.ID, "BATCH_ACCEPT", t.TempDir(), authorized); code != "ok" {
		t.Fatal(code)
	}
	changed := one
	changed.Name = "other.txt"
	frame.Offer = &changed
	changedManifest := fileBatchOffer{fileManifest: fileManifest{ID: manifest.ID, Files: []FileOffer{changed, two}}}
	frame.Batch = &changedManifest
	receiver.files.updateFromPeerWire(peer, frame, true, true, authorized)
	view := receiver.FileTransfersWithBatch(true)
	if len(view.Incoming) != 0 || view.Batch == nil || view.Batch.Files[0].Name != one.Name {
		t.Fatalf("accepted a modified file list: %+v", view)
	}
	replacement := fileBatchOffer{fileManifest: fileManifest{ID: strings.Repeat("4", 32), Files: []FileOffer{one, two}}}
	receiver.files.updateFromPeerWire(peer, fileFrame{Batch: &replacement}, true, true, authorized)
	receiver.files.updateFromPeerWire(peer, fileFrame{Batch: &changedManifest}, true, true, authorized)
	if code := receiver.DecideFileBatch(peer, review.ID, "BATCH_ACCEPT", t.TempDir(), authorized); code != "stale_offer" {
		t.Fatalf("an old review approved a newer manifest using the same wire ID: %s", code)
	}
}

func TestFileBatchFallsBackToIndividualOffersWithoutBothCapabilities(t *testing.T) {
	m := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
	oldPeer := strings.Repeat("a", 64)
	observeBatchPeer(m, oldPeer, FileBatchGeneration-1)
	allowed := func() bool { return true }
	if got := m.QueueFiles(t.Context(), oldPeer, queueSources(t, "old.txt", "next.txt"), allowed); got != "ok" {
		t.Fatal(got)
	}
	m.runNextQueuedFile(t.Context(), func(context.Context, string) bool { return true })
	frame := m.files.frameMode(oldPeer, true, "")
	if frame.Batch != nil || frame.Offer == nil || frame.Offer.Name != "old.txt" {
		t.Fatalf("an older device did not get its first individual offer: %+v", frame)
	}
}

func TestFileBatchCanBePulledWithOneApproval(t *testing.T) {
	sender := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
	receiver := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
	senderID, receiverID := strings.Repeat("e", 64), strings.Repeat("f", 64)
	observeBatchPeer(sender, receiverID, FileBatchGeneration)
	observeBatchPeer(receiver, senderID, FileBatchGeneration)
	authorized := func() bool { return true }
	next := func() { sender.runNextQueuedFile(t.Context(), func(context.Context, string) bool { return true }) }
	if code := sender.QueueFiles(t.Context(), receiverID, queueSources(t, "pulled.txt", "also.txt"), authorized); code != "ok" {
		t.Fatal(code)
	}
	next()
	server := httptest.NewTLSServer(sender.handler(receiverID, authorized))
	defer server.Close()
	var pacing filePacing
	poll := func() {
		waitForChunkPacing(sender, receiver)
		receiver.pollDeviceFiles(t.Context(), server.Client(), server.Client(), server.URL, senderID,
			receiver.files.fileFrameWire(senderID, true, true, "", ""), true, &pacing, authorized)
		receiver.workers.Wait()
	}
	poll()
	batch := receiver.FileTransfersWithBatch(true).Batch
	if batch == nil {
		t.Fatal("connector did not see the listener's batch")
	}
	folder := t.TempDir()
	if code := receiver.DecideFileBatch(senderID, batch.ID, "BATCH_ACCEPT", folder, authorized); code != "ok" {
		t.Fatal(code)
	}
	poll()
	for _, item := range batch.Files {
		next()
		poll() // Obtain and accept the next offer.
		poll() // Send the accepted offset and pull its bytes.
		poll() // Report completion to the sender.
		if got, err := os.ReadFile(filepath.Join(folder, receivedDirectory, item.Name)); err != nil || string(got) != item.Name {
			t.Fatalf("%s was not pulled from the batch: %q, %v", item.Name, got, err)
		}
	}
}

func TestFileBatchPullReplaysSavedReceiptAfterReceiverRestart(t *testing.T) {
	sender := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
	receiveBase := t.TempDir()
	receiver := openFileAgentGeneration(t, receiveBase, FileBatchGeneration)
	senderID, receiverID := strings.Repeat("e", 64), strings.Repeat("f", 64)
	authorized := func() bool { return true }
	allowed := func(context.Context, string) bool { return true }
	observeBatchPeer(sender, receiverID, FileBatchGeneration)
	folder := t.TempDir()
	if code := sender.QueueFiles(t.Context(), receiverID, queueSources(t, "saved.txt", "next.txt"), authorized); code != "ok" {
		t.Fatal(code)
	}
	sender.runNextQueuedFile(t.Context(), allowed)
	server := httptest.NewTLSServer(sender.handler(receiverID, authorized))
	defer server.Close()
	var pacing filePacing
	poll := func() {
		t.Helper()
		waitForChunkPacing(sender, receiver)
		observeBatchPeer(receiver, senderID, FileBatchGeneration)
		receiver.pollDeviceFiles(t.Context(), server.Client(), server.Client(), server.URL, senderID,
			receiver.files.fileFrameWire(senderID, true, true, "", ""), true, &pacing, authorized)
		receiver.workers.Wait()
	}
	poll()
	batch := receiver.FileTransfersWithBatch(true).Batch
	if batch == nil {
		t.Fatal("no batch to approve")
	}
	if code := receiver.DecideFileBatch(senderID, batch.ID, "BATCH_ACCEPT", folder, authorized); code != "ok" {
		t.Fatal(code)
	}
	poll()
	sender.runNextQueuedFile(t.Context(), allowed)
	poll() // Accept the first file.
	poll() // Pull and save it before sending the completion receipt.
	if got, err := os.ReadFile(filepath.Join(folder, receivedDirectory, "saved.txt")); err != nil || string(got) != "saved.txt" {
		t.Fatalf("first file was not saved: %q, %v", got, err)
	}
	if out := sender.FileTransfers().Outgoing; out == nil || out.State != fileSending {
		t.Fatalf("unexpected sender state before the receiver restart: %+v", out)
	}
	if err := receiver.Close(); err != nil {
		t.Fatal(err)
	}
	receiver = openFileAgentGeneration(t, receiveBase, FileBatchGeneration)
	poll() // Receive the same offer and recover the saved receipt.
	poll() // Return the receipt to the sender.
	queue := sender.FileTransfersWithBatch(true).Queue
	if queue.Items[0].State != fileDone || queue.Items[1].State != fileQueued {
		t.Fatalf("saved receipt did not advance the sender queue: %+v", queue.Items)
	}
	sender.runNextQueuedFile(t.Context(), allowed)
	poll()
	poll()
	poll()
	if got, err := os.ReadFile(filepath.Join(folder, receivedDirectory, "next.txt")); err != nil || string(got) != "next.txt" {
		t.Fatalf("next file was not pulled: %q, %v", got, err)
	}
	if files, err := os.ReadDir(filepath.Join(folder, receivedDirectory)); err != nil || len(files) != 2 {
		t.Fatalf("receipt replay created unexpected files: %v, %v", files, err)
	}
}

func TestFileBatchContinuesAfterCancelingAcceptedFile(t *testing.T) {
	sender := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
	receiver := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
	senderID, receiverID := strings.Repeat("a", 64), strings.Repeat("b", 64)
	authorized := func() bool { return true }
	allowed := func(_ context.Context, peer string) bool { return peer == receiverID }
	observeBatchPeer(sender, receiverID, FileBatchGeneration)
	observeBatchPeer(receiver, senderID, FileBatchGeneration)
	if code := sender.QueueFiles(t.Context(), receiverID, queueSources(t, "canceled.txt", "next.txt"), authorized); code != "ok" {
		t.Fatal(code)
	}
	next := func() { sender.runNextQueuedFile(t.Context(), allowed) }
	next()
	server := httptest.NewTLSServer(sender.handler(receiverID, authorized))
	defer server.Close()
	var pacing filePacing
	poll := func() {
		t.Helper()
		waitForChunkPacing(sender, receiver)
		receiver.pollDeviceFiles(t.Context(), server.Client(), server.Client(), server.URL, senderID,
			receiver.files.fileFrameWire(senderID, true, true, "", ""), true, &pacing, authorized)
		receiver.workers.Wait()
	}

	poll()
	batch := receiver.FileTransfersWithBatch(true).Batch
	if batch == nil || len(batch.Files) != 2 {
		t.Fatalf("receiver did not see both batch files: %+v", batch)
	}
	first, second := batch.Files[0], batch.Files[1]
	folder := t.TempDir()
	if code := receiver.DecideFileBatch(senderID, batch.ID, "BATCH_ACCEPT", folder, authorized); code != "ok" {
		t.Fatal(code)
	}
	poll()
	next()
	poll() // Accept the first item before any of its bytes are pulled.
	incoming := receiver.FileTransfers().Incoming
	if len(incoming) != 1 || incoming[0].ID != first.ID || incoming[0].State != fileAccepted {
		t.Fatalf("first file was not accepted: %+v", incoming)
	}

	if code := sender.DecideFile(receiverID, first.ID, "CANCEL", "", authorized); code != "ok" {
		t.Fatal(code)
	}
	next() // Prepare the next offer before the receiver can observe an empty frame.
	if out := sender.FileTransfers().Outgoing; out == nil || out.ID != second.ID {
		t.Fatalf("sender did not advance after cancellation: %+v", out)
	}
	poll()
	incoming = receiver.FileTransfers().Incoming
	if len(incoming) != 1 || incoming[0].ID != second.ID || incoming[0].State != fileAccepted {
		t.Fatalf("receiver did not accept the next offered file: %+v", incoming)
	}
	poll() // Pull and save the second file.
	poll() // Return its completion receipt.
	items := sender.FileTransfersWithBatch(true).Queue.Items
	if items[0].State != fileCanceled || items[1].State != fileDone {
		t.Fatalf("unexpected final queue state: %+v", items)
	}
	savedFolder := filepath.Join(folder, receivedDirectory)
	if got, err := os.ReadFile(filepath.Join(savedFolder, second.Name)); err != nil || string(got) != second.Name {
		t.Fatalf("next file was not saved: %q, %v", got, err)
	}
	if files, err := os.ReadDir(savedFolder); err != nil || len(files) != 1 {
		t.Fatalf("canceled file left a file behind: %v, %v", files, err)
	}
}

func TestFileBatchApprovalExpiryCompletesActiveFileAndStopsQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sender := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
		receiver := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
		senderID, receiverID := strings.Repeat("a", 64), strings.Repeat("b", 64)
		authorized := func() bool { return true }
		allowed := func(_ context.Context, peer string) bool { return peer == receiverID }
		observe := func() {
			observeBatchPeer(sender, receiverID, FileBatchGeneration)
			observeBatchPeer(receiver, senderID, FileBatchGeneration)
		}
		observe()
		paths := queueSources(t, "started.bin", "waiting.txt")
		payload := append(bytes.Repeat([]byte{19}, fileChunkSize), []byte("tail after approval expiry")...)
		if err := os.WriteFile(paths[0], payload, 0600); err != nil {
			t.Fatal(err)
		}
		if code := sender.QueueFiles(t.Context(), receiverID, paths, authorized); code != "ok" {
			t.Fatal(code)
		}
		next := func() { sender.runNextQueuedFile(t.Context(), allowed) }
		next() // Prepare the manifest.
		client := &http.Client{Transport: batchTestTransport{receiver.handler(senderID, authorized)}}
		var pacing filePacing
		poll := func() {
			t.Helper()
			waitForChunkPacing(sender, receiver)
			observe()
			sender.pollDeviceFiles(t.Context(), client, client, "https://batch.test", receiverID,
				sender.files.fileFrameWire(receiverID, true, true, "", ""), true, &pacing, authorized)
			sender.workers.Wait()
		}
		expires := time.Now().Add(fileBatchLifetime)
		poll()
		batch := receiver.FileTransfersWithBatch(true).Batch
		if batch == nil || batch.State != fileWaiting || len(batch.Files) != 2 {
			t.Fatalf("receiver did not get the batch to review: %+v", batch)
		}
		folder := t.TempDir()
		if code := receiver.DecideFileBatch(senderID, batch.ID, "BATCH_ACCEPT", folder, authorized); code != "ok" {
			t.Fatal(code)
		}
		poll()

		time.Sleep(time.Until(expires.Add(-time.Second)))
		observe()
		next()
		poll()
		first, second := batch.Files[0], batch.Files[1]
		incoming := receiver.FileTransfersWithBatch(true).Incoming
		if len(incoming) != 1 || incoming[0].ID != first.ID || incoming[0].State != fileReading ||
			incoming[0].Verified == nil || *incoming[0].Verified != fileChunkSize {
			t.Fatalf("first file did not start before approval expired: %+v", incoming)
		}

		time.Sleep(time.Until(expires))
		if view := receiver.FileTransfersWithBatch(true).Batch; view != nil {
			t.Fatalf("batch approval remained visible at its expiry: %+v", view)
		}
		poll() // Commit the active file's final chunk after expiry.
		poll() // Observe its completion receipt on the sender.
		next() // Resolve the remaining queue against the expired approval.
		poll()
		view := sender.FileTransfersWithBatch(true)
		if view.Outgoing == nil || view.Outgoing.ID != first.ID || view.Outgoing.State != fileDone ||
			view.Queue == nil || len(view.Queue.Items) != 2 || view.Queue.Items[0].State != fileDone ||
			view.Queue.Items[1].ID != second.ID || view.Queue.Items[1].State != fileExpired {
			t.Fatalf("expiry affected the active file or allowed the queued file: outgoing=%+v queue=%+v", view.Outgoing, view.Queue)
		}
		destination := filepath.Join(folder, receivedDirectory)
		if data, err := os.ReadFile(filepath.Join(destination, first.Name)); err != nil || !bytes.Equal(data, payload) {
			t.Fatal("active file was not saved intact after expiry", err)
		}
		if entries, err := os.ReadDir(destination); err != nil || len(entries) != 1 {
			t.Fatalf("expiry created an unexpected file: %v, %v", entries, err)
		}
	})
}

// Keep the HTTP framing and handler dispatch while letting synctest advance the clock.
type batchTestTransport struct{ handler http.Handler }

func (transport batchTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.Body != nil {
		defer request.Body.Close()
	}
	response := httptest.NewRecorder()
	transport.handler.ServeHTTP(response, request)
	return response.Result(), nil
}

func TestFileBatchDeclineStopsQueue(t *testing.T) {
	m := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
	peer := strings.Repeat("a", 64)
	observeBatchPeer(m, peer, FileBatchGeneration)
	authorized := func() bool { return true }
	if got := m.QueueFiles(t.Context(), peer, queueSources(t, "one.txt", "two.txt"), authorized); got != "ok" {
		t.Fatal(got)
	}
	run := func() { m.runNextQueuedFile(t.Context(), func(context.Context, string) bool { return true }) }
	run()
	batch := m.files.fileFrameWire(peer, true, true, "", "").Batch
	m.files.updateFromPeerWire(peer, fileFrame{BatchReceipt: &fileBatchReceipt{ID: batch.ID, State: fileDeclined}}, true, true, authorized)
	run()
	view := m.FileTransfersWithBatch(true)
	if view.Outgoing != nil || view.Queue.Items[0].State != fileDeclined || view.Queue.Items[1].State != fileDeclined {
		t.Fatalf("decline did not stop the whole queue: %+v", view)
	}
}

func TestFolderBatchKeepsDistinctPathsAcrossRestart(t *testing.T) {
	ctx := t.Context()
	baseA, baseB, save := t.TempDir(), t.TempDir(), t.TempDir()
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	allow := func() bool { return true }
	allowed := func(_ context.Context, peer string) bool { return peer == b }
	sender := openFileAgentGeneration(t, baseA, LargeFileGeneration)
	receiver := openFileAgentGeneration(t, baseB, LargeFileGeneration)
	root := filepath.Join(t.TempDir(), "Album")
	const name = "same.bin"
	subdirs := []string{"left", "right"}
	payloads := []string{"first", "other"}
	for i, sub := range subdirs {
		dir := filepath.Join(root, "shared", sub)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(payloads[i]), 0600); err != nil {
			t.Fatal(err)
		}
	}
	selection := PreviewFolder(root, nil)
	folder, paths, ok := selection.Confirm()
	if !ok || len(paths) != 2 {
		t.Fatal(selection.Code, paths)
	}
	observeLarge(sender, b)
	if code := sender.QueueSelection(ctx, b, folder, paths, allow); code != "ok" {
		t.Fatal(code)
	}
	sender.runNextQueuedFile(ctx, allowed)
	var reviewID string
	var ids [2]string
	for i, sub := range subdirs {
		if i == 1 {
			if err := sender.Close(); err != nil {
				t.Fatal(err)
			}
			if err := receiver.Close(); err != nil {
				t.Fatal(err)
			}
			sender = openFileAgentGeneration(t, baseA, LargeFileGeneration)
			receiver = openFileAgentGeneration(t, baseB, LargeFileGeneration)
		}
		server := httptest.NewTLSServer(receiver.handler(a, allow))
		t.Cleanup(server.Close)
		client := server.Client()
		client.Timeout = 5 * time.Second
		var pacing filePacing
		poll := func() {
			waitForChunkPacing(sender, receiver)
			observeLarge(sender, b)
			observeLarge(receiver, a)
			sender.pollDeviceFiles(ctx, client, client, server.URL, b, sender.files.fileFrameWire(b, true, true, "", ""), true, &pacing, allow)
			sender.workers.Wait()
		}
		poll()
		batch := receiver.FileTransfersWithBatch(true).Batch
		if batch == nil || len(batch.Files) != 2 {
			t.Fatal("missing batch", batch)
		}
		if i == 0 {
			reviewID = batch.ID
			for k, file := range batch.Files {
				if file.Name != name || file.Folder != "Album/shared/"+subdirs[k] {
					t.Fatal(file)
				}
				ids[k] = file.ID
			}
			if code := receiver.DecideFileBatch(a, reviewID, "BATCH_ACCEPT", save, allow); code != "ok" {
				t.Fatal(code)
			}
			poll()
		} else if batch.ID != reviewID || batch.State != fileAccepted || batch.Files[i].ID != ids[i] {
			t.Fatal("lost approved manifest", batch)
		}
		sender.runNextQueuedFile(ctx, allowed)
		poll()
		poll()
		if out := sender.FileTransfers().Outgoing; out == nil || out.ID != ids[i] || out.State != fileDone {
			t.Fatal(sub, out)
		}
		if i == 1 {
			poll()
		}
		server.Close()
	}
	result := receiver.FileTransfersWithBatch(true)
	if result.Batch != nil || len(result.History) != 2 {
		t.Fatal("unexpected final state", result)
	}
	for i, sub := range subdirs {
		dir := filepath.Join(save, receivedDirectory, "Album", "shared", sub)
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(data) != payloads[i] {
			t.Fatalf("%s: %q (%v)", sub, data, err)
		}
		found := false
		for _, r := range result.History {
			if r.ID == ids[i] && r.Peer == a && r.State == fileDone && r.Directory == dir && r.Name == name {
				found = true
			}
		}
		if !found {
			t.Fatal("receipt does not match destination", sub, result.History)
		}
	}
}

func TestFileBatchQueueNextPreservesReviewedOrder(t *testing.T) {
	ctx := t.Context()
	sender := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
	receiver := openFileAgentGeneration(t, t.TempDir(), FileBatchGeneration)
	from, to := strings.Repeat("a", 64), strings.Repeat("b", 64)
	authorize := func() bool { return true }
	allowed := func(_ context.Context, peer string) bool { return peer == to }
	observeBatchPeer(sender, to, FileBatchGeneration)
	observeBatchPeer(receiver, from, FileBatchGeneration)
	server := httptest.NewTLSServer(receiver.handler(from, authorize))
	defer server.Close()
	client := server.Client()
	var pacing filePacing
	poll := func() {
		waitForChunkPacing(sender, receiver)
		sender.pollDeviceFiles(ctx, client, client, server.URL, to,
			sender.files.fileFrameWire(to, true, true, "", ""), true, &pacing, authorize)
		sender.workers.Wait()
	}

	if code := sender.QueueFiles(ctx, to, queueSources(t, "one.txt", "two.txt"), authorize); code != "ok" {
		t.Fatal(code)
	}
	items := sender.FileTransfersWithQueue(false).Queue.Items
	if code := sender.EditFileQueue("QUEUE_NEXT", items[1].ID); code != "ok" {
		t.Fatalf("before manifest: %s", code)
	}
	sender.runNextQueuedFile(ctx, allowed)
	poll()
	batch := receiver.FileTransfersWithBatch(true).Batch
	if batch == nil || len(batch.Files) != 2 || batch.Files[0].ID != items[1].ID {
		t.Fatal("review did not reflect the requested order")
	}
	folder := t.TempDir()
	if code := receiver.DecideFileBatch(from, batch.ID, "BATCH_ACCEPT", folder, authorize); code != "ok" {
		t.Fatal(code)
	}
	poll()
	if code := sender.EditFileQueue("QUEUE_NEXT", items[0].ID); code != "busy" {
		t.Errorf("changed approved order: %s", code)
	}
	for range 2 {
		sender.runNextQueuedFile(ctx, allowed)
		poll()
		poll()
	}
	for _, item := range sender.FileTransfersWithQueue(false).Queue.Items {
		if item.State != fileDone {
			t.Errorf("%s ended in %s", item.Name, item.State)
		}
		data, err := os.ReadFile(filepath.Join(folder, receivedDirectory, item.Name))
		if err != nil || string(data) != item.Name {
			t.Errorf("%s not received intact: %v", item.Name, err)
		}
	}
}

func TestFileBatchRetriesOnlyFailedPublication(t *testing.T) {
	for _, mode := range []string{"write", "corrupt"} {
		t.Run(mode, func(t *testing.T) {
			base := t.TempDir()
			sender := openFileAgentGeneration(t, base, MultiFileGeneration)
			peer := strings.Repeat("c", 64)
			path := filepath.Join(sender.path, fileBatchSendName)
			if mode == "corrupt" {
				if err := sender.Close(); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
					t.Fatal(err)
				}
				sender = openFileAgentGeneration(t, base, MultiFileGeneration)
			} else if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			observeBatchPeer(sender, peer, FileBatchGeneration)
			if code := sender.QueueFiles(t.Context(), peer, queueSources(t, "a.txt", "b.txt"), func() bool { return true }); code != "ok" {
				t.Fatal(code)
			}
			q := sender.FileTransfersWithQueue(false).Queue
			step := func() { sender.runNextQueuedFile(t.Context(), func(context.Context, string) bool { return true }) }
			frame := func() fileFrame { return sender.files.fileFrameWire(peer, true, true, "", "") }
			step()
			step()
			if v := frame(); v.Batch != nil || v.Offer != nil || !sender.FileTransfersWithQueue(false).Queue.Unavailable {
				t.Fatal("published without durable batch")
			}
			if mode == "corrupt" {
				if data, err := os.ReadFile(path); err != nil || string(data) != "broken" {
					t.Fatal("overwrote unreadable batch", err)
				}
				return
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			sender.runNextQueuedFile(ctx, func(context.Context, string) bool {
				cancel()
				return true
			})
			cancel()
			if frame().Batch != nil || !sender.FileTransfersWithQueue(false).Queue.Unavailable {
				t.Fatal("canceled recovery published the batch")
			}
			step()
			v := frame()
			if v.Batch == nil || v.Batch.ID != q.ID || len(v.Batch.Files) != 2 || v.Offer != nil || sender.FileTransfersWithQueue(false).Queue.Unavailable {
				t.Fatalf("missing restored review: %+v", v)
			}
			var disk sendFileBatch
			if err := readBatchState(sender.files.history.directory, fileBatchSendName, &disk); err != nil || disk.Peer != peer || !disk.Manifest.equal(v.Batch.fileManifest) {
				t.Fatal("batch not persisted", err)
			}
			for i, entry := range v.Batch.Files {
				if entry.ID != q.Items[i].ID {
					t.Fatal("changed file identity")
				}
			}
		})
	}
}

func TestFileBatchRecoversCompletionWithoutAnotherSenderPoll(t *testing.T) {
	base := t.TempDir()
	m := openFileAgentGeneration(t, base, MultiFileGeneration)
	peer, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	first, second := deviceFileTestOffer([]byte("first")), deviceFileTestOffer([]byte("second"))
	second.ID, second.Name = strings.Repeat("f", 32), "second.txt"
	offer := fileBatchOffer{fileManifest: fileManifest{ID: strings.Repeat("3", 32), Files: []FileOffer{first, second}}}
	allow := func() bool { return true }
	m.files.updateFromPeerWire(peer, fileFrame{Batch: &offer}, true, true, allow)
	review := m.FileTransfersWithBatch(true).Batch
	if review == nil {
		t.Fatal("missing batch")
	}
	if code := m.DecideFileBatch(peer, review.ID, "BATCH_ACCEPT", t.TempDir(), allow); code != "ok" {
		t.Fatal(code)
	}
	path := filepath.Join(m.path, fileBatchReceiveName)
	if err := os.Rename(path, path+".bak"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	// The sender canceled the remaining files, then rotated to the next peer.
	offer.Complete = true
	m.files.updateFromPeerWire(peer, fileFrame{Batch: &offer}, true, true, allow)
	tick := func() { m.runNextQueuedFile(t.Context(), func(context.Context, string) bool { return true }) }
	tick()
	receipt := func() *fileBatchReceipt { return m.files.fileFrameWire(peer, true, true, "", offer.ID).BatchReceipt }
	if r := receipt(); r != nil && r.State == fileDone {
		t.Fatal("acknowledged before persistence")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".bak", path); err != nil {
		t.Fatal(err)
	}
	tick()
	if r := receipt(); r == nil || r.ID != offer.ID || r.State != fileDone {
		t.Fatalf("completion was lost: %+v", r)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := openFileAgentGeneration(t, base, MultiFileGeneration)
	if b := restarted.FileTransfersWithBatch(true).Batch; b != nil {
		t.Fatal("reopened completed batch", b)
	}
	offer.ID, offer.Complete = strings.Repeat("4", 32), false
	restarted.files.updateFromPeerWire(other, fileFrame{Batch: &offer}, true, true, allow)
	if b := restarted.FileTransfersWithBatch(true).Batch; b == nil || b.Peer != other || b.State != fileWaiting {
		t.Fatalf("next sender blocked: %+v", b)
	}
}
