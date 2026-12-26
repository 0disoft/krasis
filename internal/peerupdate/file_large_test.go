//go:build linux || windows

package peerupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func observeLarge(m *Manager, id string) {
	m.observePeer(id, PeerInfo{Protocol: 2, Generation: 626, Features: PeerCapabilities{DeviceFiles: true, DeviceFileBatch: true, DeviceFileResume: true, DeviceFileLarge: true}})
}

func TestLargeFileLimits(t *testing.T) {
	m := openFileAgentGeneration(t, t.TempDir(), 626)
	peer := strings.Repeat("a", 64)
	ok := func() bool { return true }
	var paths []string
	root := t.TempDir()
	for i := 0; i < 51; i++ {
		path := filepath.Join(root, fmt.Sprint(i))
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	observeBatchPeer(m, peer, 625)
	if code := m.QueueFiles(t.Context(), peer, paths[:13], ok); code != "queue_full" {
		t.Fatal(code)
	}
	if err := os.Truncate(paths[0], LegacyFileBytes+1); err != nil {
		t.Fatal(err)
	}
	if code := m.OfferFile(t.Context(), peer, paths[0], ok); code != "file_too_large" {
		t.Fatal(code)
	}
	observeLarge(m, peer)
	if code := m.QueueFiles(t.Context(), peer, paths, ok); code != "queue_full" {
		t.Fatal(code)
	}
	if code := m.QueueFiles(t.Context(), peer, paths[:50], ok); code != "ok" {
		t.Fatal(code)
	}
	q := m.FileTransfersWithQueue(false).Queue
	if len(q.Items) != 50 || q.Items[0].Bytes != LegacyFileBytes+1 || q.Items[0].State != fileQueued {
		t.Fatal(q)
	}
	offer := FileOffer{ID: strings.Repeat("c", 32), Name: "data", Bytes: 1 << 30, SHA256: peer}
	if !offer.valid() {
		t.Fatal("1 GiB rejected")
	}
	offer.Bytes++
	if offer.valid() {
		t.Fatal("over limit")
	}
}

func TestFolderReviewAndRetry(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
	}
	retry := &FileQueueView{Items: []QueuedFile{{State: fileDone, Name: "a", Folder: filepath.Base(root)}, {State: fileFailed, Name: "b", Folder: filepath.Base(root)}}}
	s := PreviewFolder(root, retry)
	if s.Code != "ok" || len(s.Files) != 1 || s.Files[0].Name != "b" {
		t.Fatal(s)
	}
	if err := os.WriteFile(filepath.Join(root, "b"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := s.Confirm(); ok {
		t.Fatal("stale review")
	}
	for _, dir := range []string{"../x", "/x", "x//b", "c:/test", "a/CON", "a/..", "a\\b"} {
		if validFolderName(dir, "file") {
			t.Fatal(dir)
		}
	}
	if validTree([]FileOffer{{Folder: "root", Name: "A"}, {Folder: "root/a", Name: "data"}}) {
		t.Fatal("file/directory collision")
	}
}

func TestLargePacing(t *testing.T) {
	now := time.Now()
	var p filePacing
	var n int64
	r := &fileReceipt{ID: "id", Offset: &n}
	p.track(false, time.Millisecond, now, r, nil)
	if p.interval(fileControlInterval) != 500*time.Millisecond {
		t.Fatal("active")
	}
	p.track(true, time.Millisecond, now.Add(time.Second), r, nil)
	if p.interval(fileFastControlInterval) != time.Second {
		t.Fatal("stall")
	}
	n = fileChunkSize
	p.track(true, time.Millisecond, now.Add(2*time.Second), r, nil)
	if p.interval(fileFastControlInterval) != 125*time.Millisecond {
		t.Fatal("idle")
	}
	p.track(true, 200*time.Millisecond, now.Add(2*time.Second), r, nil)
	if !p.slow {
		t.Fatal("latency")
	}
}

func TestFolderRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { exerciseFolder(t, 2*fileChunkSize+7, 6*time.Hour) })
}
func BenchmarkWorkspaceFolderBoundary(b *testing.B) {
	for _, size := range []int64{LegacyFileBytes - 1, LegacyFileBytes, LegacyFileBytes + 1} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			b.SetBytes(size)
			for b.Loop() {
				exerciseFolder(b, size, 0)
			}
		})
	}
}

func BenchmarkGiBFolderRestart(b *testing.B) {
	b.SetBytes(1 << 30)
	for b.Loop() {
		exerciseFolder(b, 1<<30, 0)
	}
}

// Exercise both disk checkpoints, serialised control frames and chunk hashes.
// Drive the next chunk directly to measure storage independently of LAN pacing.
func exerciseFolder(t testing.TB, size int64, downtime time.Duration) {
	ctx := t.Context()
	baseA, baseB, save := t.TempDir(), t.TempDir(), t.TempDir()
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	sender := openFileAgentGeneration(t, baseA, 626)
	receiver := openFileAgentGeneration(t, baseB, 626)
	observeLarge(sender, b)
	observeLarge(receiver, a)
	root := filepath.Join(t.TempDir(), "Photos")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "sub", "photo.bin")
	if err := os.WriteFile(path, []byte("header"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
	selection := PreviewFolder(root, nil)
	directory, paths, valid := selection.Confirm()
	if !valid || selection.Bytes != size {
		t.Fatal(selection.Code, selection.Bytes)
	}
	allow := func() bool { return true }
	allowed := func(context.Context, string) bool { return true }
	if code := sender.QueueSelection(ctx, b, directory, paths, allow); code != "ok" {
		t.Fatal(code)
	}
	sender.runNextQueuedFile(ctx, allowed)
	pass := func(from, to *Manager, source, dest string) {
		body, err := json.Marshal(from.files.fileFrameWire(dest, true, true, "", ""))
		if err != nil {
			t.Fatal(err)
		}
		frame, err := readFileFrameWire(bytes.NewReader(body), true, true)
		if err != nil {
			t.Fatal(err, string(body))
		}
		to.files.updateFromPeerWire(source, frame, true, true, allow)
	}
	pass(sender, receiver, a, b)
	batch := receiver.FileTransfersWithBatch(true).Batch
	if batch == nil || batch.Files[0].Folder != "Photos/sub" {
		t.Fatal(batch)
	}
	dir, _, err := openReceivedDirectory(save)
	if err != nil {
		t.Fatal(err)
	}
	dir.Close()
	if err := os.MkdirAll(filepath.Join(save, receivedDirectory, "Photos"), 0700); err != nil {
		t.Fatal(err)
	}
	if code := receiver.DecideFileBatch(a, batch.ID, "BATCH_ACCEPT", save, allow); code != "folder_exists" {
		t.Fatal(code)
	}
	if code := receiver.DecideFileBatch(a, batch.ID, "BATCH_COPY", save, allow); code != "ok" {
		t.Fatal(code)
	}
	pass(receiver, sender, b, a)
	sender.runNextQueuedFile(ctx, allowed)
	pass(sender, receiver, a, b)
	id := batch.Files[0].ID
	data := make([]byte, fileChunkSize)
	for off := int64(0); off < size; off += fileChunkSize {
		if off == fileChunkSize {
			if err := sender.Close(); err != nil {
				t.Fatal(err)
			}
			if err := receiver.Close(); err != nil {
				t.Fatal(err)
			}
			time.Sleep(downtime)
			sender = openFileAgentGeneration(t, baseA, 626)
			receiver = openFileAgentGeneration(t, baseB, 626)
			observeLarge(sender, b)
			observeLarge(receiver, a)
			pass(sender, receiver, a, b)
		}
		pass(receiver, sender, b, a)
		out, in := sender.files.out, receiver.files.in[a]
		if out == nil || in == nil || out.ID != id || in.ID != id || in.offset != off || out.offset != off {
			t.Fatal("offset", off)
		}
		n := min(size-off, fileChunkSize)
		send := fileChunk{job: out, file: out.file, offset: off, size: n}
		recv := fileChunk{job: in, dir: in.dir, offset: off, size: n}
		in.State = fileReading
		if err := send.readInto(ctx, data[:n], allow); err != nil {
			t.Fatal(err)
		}
		if !receiver.files.commitChunk(ctx, recv, bytes.NewReader(data[:n]), n, chunkSHA(data[:n]), allow) {
			t.Fatal("commit", off)
		}
	}
	pass(receiver, sender, b, a)
	if sender.files.out.State != fileDone {
		t.Fatal(sender.files.out.State)
	}
	target := filepath.Join(save, receivedDirectory, "Krasis-"+batch.ID[:12], "sub", "photo.bin")
	if info, err := os.Stat(target); err != nil || info.Size() != size {
		t.Fatal(info, err)
	}
	digest := func(name string) [sha256.Size]byte {
		f, e := os.Open(name)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		h := sha256.New()
		if n, e := io.Copy(h, f); e != nil || n != size {
			t.Fatal(n, e)
		}
		return [sha256.Size]byte(h.Sum(nil))
	}
	if digest(path) != digest(target) {
		t.Fatal("resumed folder content mismatch")
	}
	if _, err := os.Stat(filepath.Join(save, receivedDirectory, "Photos", "sub")); !os.IsNotExist(err) {
		t.Fatal("modified existing folder")
	}
	if _, err := sender.files.history.directory.Open(sendSpoolName(id)); !os.IsNotExist(err) {
		t.Fatal("spool cleanup", err)
	}
}

func TestLargeNegotiationAndHistory(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	m := openFileAgentGeneration(t, t.TempDir(), 626)
	other := openFileAgentGeneration(t, t.TempDir(), 626)
	data, err := json.Marshal(other.info(a))
	if err != nil {
		t.Fatal(err)
	}
	info, err := readPeerInfo(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	m.observePeer(b, info)
	if !m.LargeFiles(b) {
		t.Fatal("missing extended capability")
	}
	info.Generation = 625
	m.observePeer(b, info)
	if m.LargeFiles(b) {
		t.Fatal("legacy generation")
	}
	info.Generation = 626
	info.Features.DeviceFileLarge = false
	m.observePeer(b, info)
	if m.LargeFiles(b) {
		t.Fatal("unadvertised capability")
	}
	for i := 0; i < 101; i++ {
		m.files.history.record(FileTransferJob{ID: fmt.Sprintf("%032x", i), Peer: b, Name: "test", State: fileFailed})
	}
	history, err := readReceivedHistory(m.files.history.directory)
	if err != nil || len(history) != 100 || history[99].ID != fmt.Sprintf("%032x", 1) {
		t.Fatal(err, len(history))
	}
}

func TestFolderApprovalRollsBackOnBatchWriteFailure(t *testing.T) {
	for _, action := range []string{"BATCH_ACCEPT", "BATCH_COPY"} {
		t.Run(action, func(t *testing.T) {
			m := openFileAgentGeneration(t, t.TempDir(), 626)
			peer := strings.Repeat("a", 64)
			save := t.TempDir()
			b := receiveFileBatch{Peer: peer, ReviewID: randomID(), State: fileWaiting, Until: time.Now().Add(fileBatchLifetime),
				Manifest: fileManifest{ID: randomID(), Files: []FileOffer{{Folder: "Photos", Name: "a.png", ID: randomID(), SHA256: peer, Bytes: 42}}}}
			if !m.files.saveReceiveBatch(b) {
				t.Fatal("initial review")
			}
			// A directory in place of the state file forces atomic replacement to fail.
			dir := m.files.history.directory
			if err := dir.Remove(fileBatchReceiveName); err != nil {
				t.Fatal(err)
			}
			block, err := dir.CreateDirectory(fileBatchReceiveName, 0700)
			if err != nil {
				t.Fatal(err)
			}
			defer block.Close()
			root := "Photos"
			if action == "BATCH_COPY" {
				root = "Krasis-" + b.ReviewID[:12]
			}
			path := filepath.Join(save, receivedDirectory, root)
			decide := func() string { return m.DecideFileBatch(peer, b.ReviewID, action, save, func() bool { return true }) }
			if got := decide(); got != "resume_unavailable" {
				t.Fatal(got)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("destination left behind: %v", err)
			}
			if m.files.batchIn.State != fileWaiting {
				t.Fatal("review consumed")
			}
			if err := block.RemoveSelf(); err != nil {
				t.Fatal(err)
			}
			block.Close()
			if got := decide(); got != "ok" {
				t.Fatal(got)
			}
			if info, err := os.Stat(path); err != nil || !info.IsDir() {
				t.Fatal("committed destination missing", err)
			}
		})
	}
}

func TestNegotiatedFileFeaturesRequireEarlierLayers(t *testing.T) {
	for mask := 0; mask < 16; mask++ {
		c := PeerCapabilities{DeviceFiles: mask&1 != 0, DeviceFileResume: mask&2 != 0, DeviceFileBatch: mask&4 != 0, DeviceFileLarge: mask&8 != 0}
		for _, gen := range []int{600, FileResumeGeneration, FileBatchGeneration, LargeFileGeneration} {
			m := Manager{generation: gen}
			got := m.fileSupport(c)
			if got.resume != (gen >= FileResumeGeneration && mask&3 == 3) || got.batch != (gen >= FileBatchGeneration && mask&7 == 7) || got.large != (gen >= LargeFileGeneration && mask == 15) {
				t.Fatal(mask, gen, got)
			}
		}
	}
}

func TestReadmeTransferLimitsFollowCapabilities(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		fmt.Sprintf("up to %d MiB", LegacyFileBytes>>20),
		fmt.Sprintf("g%d large batches", LargeFileGeneration),
		fmt.Sprintf("up to %d files of up to %d GiB", MaxQueuedFiles, MaxDeviceFileBytes>>30),
		fmt.Sprintf("%d-minute window", int(fileResumeLifetime/time.Minute)),
		fmt.Sprintf("%d-hour checkpoint window", int((FileOffer{Bytes: LegacyFileBytes + 1}).lifetime()/time.Hour)),
	} {
		if !strings.Contains(string(b), expected) {
			t.Errorf("update transfer limits in README.md for %q", expected)
		}
	}
}

func TestFileFrameCompatibilityUsesRouteAndCurrentPeerCapabilities(t *testing.T) {
	m := openFileAgentGeneration(t, t.TempDir(), LargeFileGeneration)
	peer := strings.Repeat("a", 64)
	offset := int64(LegacyFileBytes + 1)
	for _, capable := range []bool{true, false} {
		if capable {
			observeLarge(m, peer)
		} else {
			observeBatchPeer(m, peer, LargeFileGeneration)
		}
		for _, batch := range []bool{false, true} {
			if !m.supportsFileFrame(peer, batch, fileFrame{Offer: &FileOffer{Bytes: LegacyFileBytes}}) {
				t.Fatal("legacy limit should not require large-file support")
			}
			for name, frame := range map[string]fileFrame{
				"large":    {Offer: &FileOffer{Bytes: offset}},
				"folder":   {Offer: &FileOffer{Folder: "docs"}},
				"receipt":  {Receipt: &fileReceipt{Offset: &offset}},
				"manifest": {Batch: &fileBatchOffer{fileManifest: fileManifest{Files: make([]FileOffer, LegacyQueuedFiles+1)}}},
			} {
				if got := m.supportsFileFrame(peer, batch, frame); got != (batch && capable) {
					t.Fatalf("%s: batch=%v capable=%v allowed=%v", name, batch, capable, got)
				}
			}
		}
	}
}
