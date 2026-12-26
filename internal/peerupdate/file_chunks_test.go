//go:build linux || windows

package peerupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/peercredentials"
)

func openFileAgent(t testing.TB, base string) *Manager {
	t.Helper()
	return openFileAgentGeneration(t, base, FileResumeGeneration)
}

func openFileAgentGeneration(t testing.TB, base string, generation int) *Manager {
	t.Helper()
	if _, err := peercredentials.ProtectSecurityDirectory(base); err != nil {
		t.Fatal(err)
	}
	m, err := Open(base, generation)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func postTestChunk(handler http.Handler, id string, offset int64, body []byte, size int64, digest string) int {
	request := httptest.NewRequest(http.MethodPost, fileResumeDataPath, bytes.NewReader(body))
	request.ContentLength = size
	request.Header.Set(deviceFileIDHeader, id)
	request.Header.Set(fileOffsetHeader, strconv.FormatInt(offset, 10))
	request.Header.Set(fileChunkHashHeader, digest)
	request.Header.Set("Content-Type", "application/octet-stream")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response.Code
}

func TestResumableFilesResumeAfterBothAgentsRestartAndDeduplicateReceipt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		senderID, receiverID := strings.Repeat("a", 64), strings.Repeat("b", 64)
		senderRoot, receiverRoot, folder := t.TempDir(), t.TempDir(), t.TempDir()
		sender, receiver := openFileAgent(t, senderRoot), openFileAgent(t, receiverRoot)
		sender.observePeer(receiverID, PeerInfo{Protocol: 2, Generation: FileResumeGeneration, Features: PeerCapabilities{DeviceFiles: true, DeviceFileResume: true}})
		payload := bytes.Repeat([]byte("consistent data across a restart"), 100000)
		source := filepath.Join(t.TempDir(), "source.txt")
		authorized := func() bool { return true }
		if err := os.WriteFile(source, payload, 0600); err != nil {
			t.Fatal(err)
		}
		if got := sender.OfferFile(t.Context(), receiverID, source, authorized); got != "ok" {
			t.Fatal(got)
		}
		offer := sender.files.frameMode(receiverID, true, "").Offer
		receiver.files.updateFromPeerMode(senderID, fileFrame{Offer: offer}, true)
		handler := receiver.handler(senderID, authorized)
		first := payload[:fileChunkSize]
		if got := postTestChunk(handler, offer.ID, 0, first, fileChunkSize, chunkSHA(first)); got != http.StatusConflict {
			t.Fatalf("inbound pre-consent status = %d", got)
		}
		if code := receiver.DecideFile(senderID, offer.ID, "ACCEPT", folder, authorized); code != "ok" {
			t.Fatal(code)
		}
		if receiver.HoldFilesForMaintenance() || sender.HoldFilesForMaintenance() {
			t.Fatal("update fence ignored active transfer")
		}
		if got := postTestChunk(receiver.handler(receiverID, authorized), offer.ID, 0, first, fileChunkSize, chunkSHA(first)); got != http.StatusConflict {
			t.Fatalf("other peer status = %d", got)
		}
		if got := postTestChunk(handler, offer.ID, 0, first, fileChunkSize, chunkSHA(first)); got != http.StatusNoContent {
			t.Fatalf("first chunk status = %d", got)
		}
		time.Sleep(250 * time.Millisecond)
		second := payload[fileChunkSize : 2*fileChunkSize]
		if got := postTestChunk(handler, offer.ID, fileChunkSize, second[:10], fileChunkSize, chunkSHA(second)); got != http.StatusUnprocessableEntity {
			t.Fatalf("truncated chunk status = %d", got)
		}
		if offset := receiver.files.frameMode(senderID, true, "").Receipt.Offset; offset == nil || *offset != fileChunkSize {
			t.Fatal("invalid chunk advanced checkpoint")
		}
		part := filepath.Join(folder, receivedDirectory, receivePartName(offer.ID))
		f, err := os.OpenFile(part, os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			t.Fatal(err)
		}
		// Simulate a crash after writing part of the next chunk but before its
		// checkpoint was committed.
		if _, err := f.Write(second[:19]); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(sender.Close(), receiver.Close()); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(source); err != nil {
			t.Fatal(err)
		}
		sender, receiver = openFileAgent(t, senderRoot), openFileAgent(t, receiverRoot)
		handler = receiver.handler(senderID, authorized)
		if st, err := os.Stat(part); err != nil || st.Size() != fileChunkSize {
			t.Fatal("uncommitted tail was not discarded", err)
		}
		var lastOffset int64
		for offset := int64(fileChunkSize); offset < offer.Bytes; offset += fileChunkSize {
			receipt := receiver.files.frameMode(senderID, true, "").Receipt
			if receipt == nil || receipt.Offset == nil || *receipt.Offset != offset {
				t.Fatalf("receipt did not resume at verified offset %d: %+v", offset, receipt)
			}
			sender.files.updateFromPeerMode(receiverID, fileFrame{Receipt: receipt}, true)
			c, ok := sender.files.reserveChunk(receiverID, offer.ID, offset, false, false)
			if !ok {
				t.Fatal("sender spool did not resume", offset)
			}
			chunk, err := c.read(t.Context(), authorized)
			sender.files.releaseChunk(false)
			if err != nil || !bytes.Equal(chunk, payload[offset:offset+c.size]) {
				t.Fatal("source data changed on restart", err)
			}
			if got := postTestChunk(handler, offer.ID, offset, chunk, c.size, chunkSHA(chunk)); got != http.StatusNoContent {
				t.Fatalf("chunk at %d: status %d", offset, got)
			}
			lastOffset = offset
			time.Sleep(250 * time.Millisecond)
		}
		if err := receiver.Close(); err != nil {
			t.Fatal(err)
		}
		receiver = openFileAgent(t, receiverRoot)
		// The sender missed the completion response and repeats its offer.
		requestBody, err := json.Marshal(fileFrame{Offer: offer})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, fileResumeControlPath, bytes.NewReader(requestBody))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		receiver.handler(senderID, authorized).ServeHTTP(response, request)
		result, err := readFileFrameMode(response.Body, true)
		if err != nil || result.Receipt == nil || result.Receipt.State != fileDone || result.Receipt.ID != offer.ID {
			t.Fatalf("did not replay completion: %+v %v", result, err)
		}
		sender.files.updateFromPeerMode(receiverID, result, true)
		if got := postTestChunk(receiver.handler(senderID, authorized), offer.ID, lastOffset, nil, 0, chunkSHA(nil)); got != http.StatusConflict {
			t.Fatalf("replayed data status = %d", got)
		}
		saved := filepath.Join(folder, receivedDirectory, offer.Name)
		contents, err := os.ReadFile(saved)
		if err != nil || chunkSHA(contents) != offer.SHA256 {
			t.Fatal("final hash mismatch", err)
		}
		entries, err := os.ReadDir(filepath.Dir(saved))
		if err != nil || len(entries) != 1 {
			t.Fatal("duplicate or partial file remained", entries, err)
		}
		if !sender.HoldFilesForMaintenance() || !receiver.HoldFilesForMaintenance() {
			t.Fatal("finished transfers still block updates")
		}
	})
}

func TestResumableFileRetriesChunkAfterCheckpointWriteFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := openFileAgent(t, t.TempDir())
		folder := t.TempDir()
		peer := strings.Repeat("d", 64)
		authorized := func() bool { return true }
		first := bytes.Repeat([]byte("A"), fileChunkSize)
		last := []byte("retry after the checkpoint becomes writable")
		payload := append(bytes.Clone(first), last...)
		offer := deviceFileTestOffer(payload)
		m.files.updateFromPeerMode(peer, fileFrame{Offer: &offer}, true)
		if code := m.DecideFile(peer, offer.ID, "ACCEPT", folder, authorized); code != "ok" {
			t.Fatal(code)
		}
		handler := m.handler(peer, authorized)
		if got := postTestChunk(handler, offer.ID, 0, first, int64(len(first)), chunkSHA(first)); got != http.StatusNoContent {
			t.Fatalf("first chunk status = %d", got)
		}
		time.Sleep(250 * time.Millisecond)

		checkpoint := filepath.Join(m.path, receiveCheckpointName)
		backup := checkpoint + ".backup"
		if err := os.Rename(checkpoint, backup); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(checkpoint, 0700); err != nil {
			t.Fatal(err)
		}
		if got := postTestChunk(handler, offer.ID, fileChunkSize, last, int64(len(last)), chunkSHA(last)); got != http.StatusUnprocessableEntity {
			t.Fatalf("failed checkpoint write status = %d", got)
		}
		receipt := m.files.frameMode(peer, true, offer.ID).Receipt
		if receipt == nil || receipt.State != fileAccepted || receipt.Offset == nil || *receipt.Offset != fileChunkSize {
			t.Fatalf("verified prefix lost after checkpoint write failure: %+v", receipt)
		}
		if err := os.Remove(checkpoint); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(backup, checkpoint); err != nil {
			t.Fatal(err)
		}
		time.Sleep(250 * time.Millisecond)
		if got := postTestChunk(handler, offer.ID, fileChunkSize, last, int64(len(last)), chunkSHA(last)); got != http.StatusNoContent {
			t.Fatalf("retried chunk status = %d", got)
		}
		saved, err := os.ReadFile(filepath.Join(folder, receivedDirectory, offer.Name))
		if err != nil || !bytes.Equal(saved, payload) {
			t.Fatal("retry did not publish the verified file", err)
		}
	})
}

func TestResumableFileRecoversWhenHistoryBecomesWritable(t *testing.T) {
	base, folder := t.TempDir(), t.TempDir()
	m := openFileAgent(t, base)
	peer := strings.Repeat("d", 64)
	authorized := func() bool { return true }
	payload := []byte("saved before the history write")
	offer := deviceFileTestOffer(payload)
	m.files.updateFromPeerMode(peer, fileFrame{Offer: &offer}, true)
	if code := m.DecideFile(peer, offer.ID, "ACCEPT", folder, authorized); code != "ok" {
		t.Fatal(code)
	}
	history := filepath.Join(m.path, receivedHistoryName)
	if err := os.Mkdir(history, 0700); err != nil {
		t.Fatal(err)
	}
	if got := postTestChunk(m.handler(peer, authorized), offer.ID, 0, payload, offer.Bytes, chunkSHA(payload)); got != http.StatusNoContent {
		t.Fatalf("file promotion status = %d", got)
	}
	if got := m.FileTransfersWithHistory(); !got.HistoryUnavailable || len(got.History) != 1 || got.History[0].State != fileDone {
		t.Fatalf("missing in-memory completion: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(m.path, receiveCheckpointName)); err != nil {
		t.Fatal("completion checkpoint was lost", err)
	}
	next := deviceFileTestOffer([]byte("next file"))
	next.ID, next.Name = strings.Repeat("f", 32), "next.txt"
	m.files.updateFromPeerMode(peer, fileFrame{Offer: &next}, true)
	if code := m.DecideFile(peer, next.ID, "ACCEPT", folder, authorized); code != "resume_unavailable" {
		t.Fatal("pending completion must survive ongoing storage failure:", code)
	}
	if err := os.Remove(history); err != nil {
		t.Fatal(err)
	}
	if code := m.DecideFile(peer, next.ID, "ACCEPT", folder, authorized); code != "ok" {
		t.Fatal("receive did not recover after the history became writable:", code)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := openFileAgent(t, base)
	status := restarted.FileTransfersWithProgress()
	if status.HistoryUnavailable || len(status.History) != 1 || status.History[0].ID != offer.ID ||
		len(status.Incoming) != 1 || status.Incoming[0].ID != next.ID {
		t.Fatalf("completion and the new checkpoint did not survive restart: %+v", status)
	}
}

func TestResumableFileRejectsInvalidFinalPublication(t *testing.T) {
	for _, tc := range []struct {
		name      string
		collision bool
	}{
		{name: "full digest differs despite valid chunk digests"},
		{name: "destination appears after first chunk", collision: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := openFileAgent(t, t.TempDir())
				folder := t.TempDir()
				peer := strings.Repeat("d", 64)
				authorized := func() bool { return true }
				first := bytes.Repeat([]byte("A"), fileChunkSize)
				last := []byte("final chunk")
				offer := deviceFileTestOffer(append(bytes.Clone(first), last...))
				if !tc.collision {
					offer.SHA256 = chunkSHA([]byte("different original file"))
				}
				m.files.updateFromPeerMode(peer, fileFrame{Offer: &offer}, true)
				if code := m.DecideFile(peer, offer.ID, "ACCEPT", folder, authorized); code != "ok" {
					t.Fatal(code)
				}
				handler := m.handler(peer, authorized)
				if status := postTestChunk(handler, offer.ID, 0, first, int64(len(first)), chunkSHA(first)); status != http.StatusNoContent {
					t.Fatalf("first chunk status = %d", status)
				}
				path := filepath.Join(folder, receivedDirectory, offer.Name)
				original := []byte("existing local file")
				if tc.collision {
					if err := os.WriteFile(path, original, 0600); err != nil {
						t.Fatal(err)
					}
				}
				time.Sleep(250 * time.Millisecond)
				if status := postTestChunk(handler, offer.ID, fileChunkSize, last, int64(len(last)), chunkSHA(last)); status != http.StatusUnprocessableEntity {
					t.Fatalf("final chunk status = %d", status)
				}
				receipt := m.files.frameMode(peer, true, offer.ID).Receipt
				if receipt == nil || receipt.ID != offer.ID || receipt.State != fileFailed || receipt.Offset != nil {
					t.Fatalf("publication failure returned the wrong receipt: %+v", receipt)
				}
				saved, err := os.ReadFile(path)
				if tc.collision {
					if err != nil || !bytes.Equal(saved, original) {
						t.Fatal("existing file changed after failed publication", err)
					}
				} else if !errors.Is(err, os.ErrNotExist) {
					t.Fatal("file with incorrect digest was published", err)
				}
				for _, temp := range []string{
					filepath.Join(folder, receivedDirectory, receivePartName(offer.ID)),
					filepath.Join(m.path, receiveCheckpointName),
				} {
					if _, err := os.Stat(temp); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("failed transfer left staging at %q: %v", temp, err)
					}
				}
				if !m.FilesReadyForMaintenance() {
					t.Fatal("failed transfer still blocks maintenance")
				}
			})
		})
	}
}

func TestResumableFileRecoversPromotionWithoutAReceipt(t *testing.T) {
	receiverRoot, folder := t.TempDir(), t.TempDir()
	m := openFileAgent(t, receiverRoot)
	peer, content := strings.Repeat("d", 64), []byte("published before process exit")
	offer := deviceFileTestOffer(content)
	m.files.updateFromPeerMode(peer, fileFrame{Offer: &offer}, true)
	if code := m.DecideFile(peer, offer.ID, "ACCEPT", folder, func() bool { return true }); code != "ok" {
		t.Fatal(code)
	}
	m.files.mu.Lock()
	j := m.files.in[peer]
	part, err := j.dir.OpenReadWrite(receivePartName(offer.ID))
	if err == nil {
		_, err = part.Write(content)
		err = errors.Join(err, part.Sync(), part.Close())
	}
	if err == nil {
		err = m.files.saveCheckpoint(receiveCheckpointName, j, offer.Bytes)
	}
	if err == nil {
		err = j.dir.PromoteNoReplace(receivePartName(offer.ID), offer.Name)
	}
	m.files.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = openFileAgent(t, receiverRoot)
	receipt := m.files.frameMode(peer, true, offer.ID).Receipt
	if receipt == nil || receipt.State != fileDone || m.files.frameMode(strings.Repeat("e", 64), true, offer.ID).Receipt != nil {
		t.Fatalf("promotion recovery was not peer-scoped: %+v", receipt)
	}
}

func TestResumableTransferExpiresAtOriginalDeadlineAfterAgentRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		senderID, receiverID := strings.Repeat("a", 64), strings.Repeat("b", 64)
		senderRoot, receiverRoot, folder := t.TempDir(), t.TempDir(), t.TempDir()
		sender, receiver := openFileAgent(t, senderRoot), openFileAgent(t, receiverRoot)
		sender.observePeer(receiverID, PeerInfo{Protocol: 2, Generation: FileResumeGeneration,
			Features: PeerCapabilities{DeviceFiles: true, DeviceFileResume: true}})
		authorized := func() bool { return true }
		content := bytes.Repeat([]byte("x"), fileChunkSize+1)
		source := filepath.Join(t.TempDir(), "source.txt")
		if err := os.WriteFile(source, content, 0600); err != nil {
			t.Fatal(err)
		}
		if got := sender.OfferFile(t.Context(), receiverID, source, authorized); got != "ok" {
			t.Fatal(got)
		}
		offer := sender.files.frameMode(receiverID, true, "").Offer
		if offer == nil {
			t.Fatal("missing outbound offer")
		}
		receiver.files.updateFromPeerMode(senderID, fileFrame{Offer: offer}, true)
		if got := receiver.DecideFile(senderID, offer.ID, "ACCEPT", folder, authorized); got != "ok" {
			t.Fatal(got)
		}
		sender.files.updateFromPeerMode(receiverID, receiver.files.frameMode(senderID, true, offer.ID), true)
		first := content[:fileChunkSize]
		if status := postTestChunk(receiver.handler(senderID, authorized), offer.ID, 0, first, fileChunkSize, chunkSHA(first)); status != http.StatusNoContent {
			t.Fatalf("first chunk status = %d", status)
		}

		const halfLifetime = 15 * time.Minute / 2
		time.Sleep(halfLifetime)
		if err := errors.Join(sender.Close(), receiver.Close()); err != nil {
			t.Fatal(err)
		}
		sender, receiver = openFileAgent(t, senderRoot), openFileAgent(t, receiverRoot)
		time.Sleep(halfLifetime - time.Nanosecond)
		synctest.Wait()
		if out := sender.FileTransfersWithProgress().Outgoing; out == nil || out.ID != offer.ID || out.State != fileWaiting {
			t.Fatalf("sender expired before the original deadline: %+v", out)
		}
		receipt := receiver.files.frameMode(senderID, true, offer.ID).Receipt
		if receipt == nil || receipt.State != fileAccepted || receipt.Offset == nil || *receipt.Offset != fileChunkSize {
			t.Fatalf("receiver lost the checkpoint before expiry: %+v", receipt)
		}
		if sender.FilesReadyForMaintenance() || receiver.FilesReadyForMaintenance() {
			t.Fatal("restored transfer did not protect maintenance")
		}

		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if out := sender.FileTransfersWithProgress().Outgoing; out == nil || out.ID != offer.ID || out.State != fileExpired {
			t.Fatalf("sender did not expire at the original deadline: %+v", out)
		}
		receipt = receiver.files.frameMode(senderID, true, offer.ID).Receipt
		if receipt == nil || receipt.State != fileExpired || receipt.Offset != nil {
			t.Fatalf("receiver did not expire at the original deadline: %+v", receipt)
		}
		for _, path := range []string{
			filepath.Join(sender.path, sendCheckpointName),
			filepath.Join(sender.path, sendSpoolName(offer.ID)),
			filepath.Join(receiver.path, receiveCheckpointName),
			filepath.Join(folder, receivedDirectory, receivePartName(offer.ID)),
			filepath.Join(folder, receivedDirectory, offer.Name),
		} {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected file after expiry at %q: %v", path, err)
			}
		}
		if !sender.FilesReadyForMaintenance() || !receiver.FilesReadyForMaintenance() {
			t.Fatal("expired transfer still blocks maintenance")
		}
	})
}

func TestFileMaintenanceFenceAllowsUnacceptedOffersAndRejectsNewStarts(t *testing.T) {
	m := openFileAgent(t, t.TempDir())
	peer := strings.Repeat("e", 64)
	offer := deviceFileTestOffer(nil)
	allowed := func() bool { return true }
	m.files.updateFromPeerMode(peer, fileFrame{Offer: &offer}, true)
	if !m.HoldFilesForMaintenance() {
		t.Fatal("unaccepted incoming offer can block updates")
	}
	if code := m.DecideFile(peer, offer.ID, "ACCEPT", t.TempDir(), allowed); code != "unavailable" {
		t.Fatal("accept passed through update fence", code)
	}
	m.ReleaseFilesForMaintenance()
	if code := m.DecideFile(peer, offer.ID, "ACCEPT", t.TempDir(), allowed); code != "ok" {
		t.Fatal("release did not restore consent path", code)
	}
	if m.FilesReadyForMaintenance() {
		t.Fatal("accepted transfer reports ready for update")
	}
}

func TestResumableChunkDoesNotOccupyFileControlLane(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := openFileAgent(t, t.TempDir())
		peer, content := strings.Repeat("e", 64), []byte("framed")
		offer := deviceFileTestOffer(content)
		m.files.updateFromPeerMode(peer, fileFrame{Offer: &offer}, true)
		authorized := func() bool { return true }
		if code := m.DecideFile(peer, offer.ID, "ACCEPT", t.TempDir(), authorized); code != "ok" {
			t.Fatal(code)
		}
		h := m.handler(peer, authorized)
		reader, writer := io.Pipe()
		defer writer.Close()
		response := make(chan int, 1)
		go func() {
			defer reader.Close()
			r := httptest.NewRequest(http.MethodPost, fileResumeDataPath, reader)
			r.ContentLength = offer.Bytes
			r.Header.Set(deviceFileIDHeader, offer.ID)
			r.Header.Set(fileOffsetHeader, "0")
			r.Header.Set(fileChunkHashHeader, chunkSHA(content))
			r.Header.Set("Content-Type", "application/octet-stream")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			response <- w.Code
		}()
		synctest.Wait()
		data, err := json.Marshal(fileFrame{Offer: &offer})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, fileResumeControlPath, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		result, err := readFileFrameMode(w.Body, true)
		if err != nil || w.Code != http.StatusOK || result.Receipt == nil ||
			result.Receipt.Offset == nil || *result.Receipt.Offset != 0 {
			t.Fatalf("file control waited for the open chunk: %d, %+v, %v", w.Code, result, err)
		}
		if _, err := writer.Write(content); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if code := <-response; code != http.StatusNoContent {
			t.Fatalf("chunk did not complete: %d", code)
		}
	})
}

func TestNewOfferReplacesCanceledResumableReceiveBetweenChunks(t *testing.T) {
	m := openFileAgent(t, t.TempDir())
	peer := strings.Repeat("a", 64)
	folder := t.TempDir()
	authorized := func() bool { return true }
	oldOffer := deviceFileTestOffer(bytes.Repeat([]byte("x"), fileChunkSize+1))
	newOffer := deviceFileTestOffer([]byte("replacement"))
	handler := m.handler(peer, authorized)
	poll := func(offer FileOffer) {
		t.Helper()
		body, err := json.Marshal(fileFrame{Offer: &offer})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, fileResumeControlPath, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("file poll returned %d", res.Code)
		}
	}
	poll(oldOffer)
	if code := m.DecideFile(peer, oldOffer.ID, "ACCEPT", folder, authorized); code != "ok" {
		t.Fatal(code)
	}
	first := bytes.Repeat([]byte("x"), fileChunkSize)
	if status := postTestChunk(handler, oldOffer.ID, 0, first, fileChunkSize, chunkSHA(first)); status != http.StatusNoContent {
		t.Fatalf("first chunk returned %d", status)
	}

	// The sender canceled and queued a new file before its next poll. The
	// receiver sees only the replacement offer, without an empty frame.
	poll(newOffer)
	transfers := m.FileTransfersWithHistory()
	if len(transfers.Incoming) != 1 || transfers.Incoming[0].ID != newOffer.ID ||
		transfers.Incoming[0].State != fileWaiting {
		t.Fatalf("replacement was not offered: %+v", transfers.Incoming)
	}
	if len(transfers.History) != 1 || transfers.History[0].ID != oldOffer.ID || transfers.History[0].State != fileCanceled {
		t.Fatalf("superseded receive was not canceled: %+v", transfers.History)
	}
	part := filepath.Join(folder, receivedDirectory, receivePartName(oldOffer.ID))
	if _, err := os.Stat(part); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("superseded partial file remains: %v", err)
	}
}

func TestFileChunkImmediatelyReturnsToStandardPacingWhenInputIsActive(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "source-")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	synctest.Test(t, func(t *testing.T) {
		j := &fileJob{FileTransferJob: FileTransferJob{State: fileSending, Bytes: 3 * fileChunkSize, ID: "job", Peer: "peer"},
			resumable: true, file: file, deadline: time.Now().Add(time.Minute)}
		files := deviceFiles{out: j}
		if _, ok := files.reserveChunk("peer", "job", 0, false, true); !ok {
			t.Fatal("initial chunk denied")
		}
		files.releaseChunk(false)
		j.offset = fileChunkSize
		time.Sleep(fileFastControlInterval)
		if _, ok := files.reserveChunk("peer", "job", j.offset, false, false); ok {
			t.Fatal("active input was paced at the fast rate")
		}
		if _, ok := files.reserveChunk("peer", "job", j.offset, false, true); !ok {
			t.Fatal("eligible second chunk was not accelerated")
		}
		files.releaseChunk(false)
		j.offset += fileChunkSize
		time.Sleep(fileControlInterval)
		if _, ok := files.reserveChunk("peer", "job", j.offset, false, false); !ok {
			t.Fatal("standard pacing did not recover")
		}
	})
}

func TestVerifiedBoostDoesNotShortenOrdinaryOrActiveDeadline(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "job")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	synctest.Test(t, func(t *testing.T) {
		j := &fileJob{FileTransferJob: FileTransferJob{State: fileSending, Bytes: 3 * fileChunkSize, ID: "id", Peer: "peer"}, file: f, resumable: true, deadline: time.Now().Add(time.Minute)}
		files := deviceFiles{out: j}
		reserve := func(fast, boost bool) bool {
			_, ok := files.reservePacedChunk("peer", "id", j.offset, false, fast, boost)
			if ok {
				files.releaseChunk(false)
			}
			return ok
		}
		if !reserve(true, true) {
			t.Fatal("initial reservation")
		}
		j.offset += fileChunkSize
		time.Sleep(fileFastControlInterval / 2)
		if reserve(false, true) || reserve(true, false) || !reserve(true, true) {
			t.Fatal("boost escaped negotiated mode")
		}
		j.offset += fileChunkSize
		time.Sleep(fileFastControlInterval)
		if reserve(false, false) || !reserve(true, false) {
			t.Fatal("active-input limit changed")
		}
	})
}

func TestFileResumeWindowUsesLiveDeadline(t *testing.T) {
	now := time.Now()
	j := fileJob{FileTransferJob: FileTransferJob{State: fileSending}, resumable: true, deadline: now.Add(45 * time.Second)}
	if got := j.view(true, true, now).ResumeSeconds; got != 45 {
		t.Fatal(got)
	}
	if j.view(false, true, now).ResumeSeconds != 0 || j.view(true, true, now.Add(time.Minute)).ResumeSeconds != 0 {
		t.Fatal("invalid resume window")
	}
	j.State = fileDone
	if j.view(true, true, now).ResumeSeconds != 0 {
		t.Fatal("completed transfer showed resume window")
	}
}

func TestResumableFileRestartAfterTerminalReceipt(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		otherPeer   bool
	}{
		{"canceled", fileCanceled, false},
		{"failed", fileFailed, false},
		{"same ID on another peer", fileCanceled, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, folder := t.TempDir(), t.TempDir()
			m := openFileAgent(t, base)
			peer, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
			allow := func() bool { return true }
			offer := deviceFileTestOffer([]byte("partial receive"))
			m.files.updateFromPeerMode(peer, fileFrame{Offer: &offer}, true)
			if code := m.DecideFile(peer, offer.ID, "ACCEPT", folder, allow); code != "ok" {
				t.Fatal(code)
			}

			// Stop at the durable boundary in finishIncoming, before checkpoint cleanup.
			m.files.mu.Lock()
			result := m.files.in[peer].FileTransferJob
			result.State = tc.state
			if tc.otherPeer {
				result.Peer = other
			}
			m.files.history.record(result)
			m.files.mu.Unlock()
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			restarted := openFileAgent(t, base)
			got := restarted.FileTransfersWithHistory()
			if len(got.History) != 1 || got.History[0].State != tc.state || got.History[0].Peer != result.Peer || got.History[0].ID != offer.ID {
				t.Fatalf("lost original receipt: %+v", got.History)
			}
			if tc.otherPeer {
				if len(got.Incoming) != 1 || got.Incoming[0].Peer != peer || got.Incoming[0].State != fileAccepted {
					t.Fatalf("unrelated receipt prevented resume: %+v", got.Incoming)
				}
				return
			}
			if len(got.Incoming) != 0 || !restarted.FilesReadyForMaintenance() {
				t.Fatalf("terminal transfer restored: %+v", got.Incoming)
			}
			for _, path := range []string{filepath.Join(restarted.path, receiveCheckpointName), filepath.Join(folder, receivedDirectory, receivePartName(offer.ID))} {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("stale receive state at %s: %v", path, err)
				}
			}
			next := deviceFileTestOffer([]byte("next"))
			next.ID = strings.Repeat("f", 32)
			restarted.files.updateFromPeerMode(other, fileFrame{Offer: &next}, true)
			if code := restarted.DecideFile(other, next.ID, "ACCEPT", folder, allow); code != "ok" {
				t.Fatalf("new receive blocked: %s", code)
			}
		})
	}
}

func TestResumableRestartAfterWorkerRepairsHistory(t *testing.T) {
	base, folder := t.TempDir(), t.TempDir()
	m := openFileAgentGeneration(t, base, FileQueueGeneration)
	peer := strings.Repeat("d", 64)
	allow := func() bool { return true }
	payload := []byte("published once before history recovery")
	offer := deviceFileTestOffer(payload)
	m.files.updateFromPeerMode(peer, fileFrame{Offer: &offer}, true)
	if code := m.DecideFile(peer, offer.ID, "ACCEPT", folder, allow); code != "ok" {
		t.Fatal(code)
	}
	history := filepath.Join(m.path, receivedHistoryName)
	if err := os.Mkdir(history, 0700); err != nil {
		t.Fatal(err)
	}
	if got := postTestChunk(m.handler(peer, allow), offer.ID, 0, payload, offer.Bytes, chunkSHA(payload)); got != http.StatusNoContent {
		t.Fatalf("final chunk status: %d", got)
	}
	before := m.FileTransfersWithHistory()
	if !before.HistoryUnavailable || len(before.History) != 1 || before.History[0].State != fileDone || before.History[0].ID != offer.ID || before.History[0].Peer != peer {
		t.Fatalf("expected one unsaved completion: %+v", before)
	}
	if err := os.Remove(history); err != nil {
		t.Fatal(err)
	}
	m.runNextQueuedFile(context.Background(), func(context.Context, string) bool { t.Fatal("unexpected outbound transfer"); return false })
	// The worker must persist the original receipt before shutdown can retry it.
	saved, err := readReceivedHistory(m.files.history.directory)
	if err != nil || len(saved) != 1 || saved[0] != before.History[0] {
		t.Fatalf("worker changed or lost the receipt: %+v, %v", saved, err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := openFileAgentGeneration(t, base, FileQueueGeneration)
	if _, err := os.Stat(filepath.Join(restarted.path, receiveCheckpointName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale receive checkpoint: %v", err)
	}
	if got := restarted.FileTransfersWithHistory(); len(got.Incoming) != 0 {
		t.Fatalf("restart revived a completed transfer: %+v", got.Incoming)
	}
	restarted.files.updateFromPeerMode(peer, fileFrame{Offer: &offer}, true)
	receipt := restarted.files.frameMode(peer, true, offer.ID).Receipt
	if receipt == nil || receipt.ID != offer.ID || receipt.State != fileDone {
		t.Fatalf("missing replayed completion: %+v", receipt)
	}
	if got := postTestChunk(restarted.handler(peer, allow), offer.ID, 0, payload, offer.Bytes, chunkSHA(payload)); got != http.StatusConflict {
		t.Fatalf("replayed final chunk status: %d", got)
	}
	after := restarted.FileTransfersWithHistory()
	// Replaying the offer caches its terminal receipt for the next connector poll.
	if len(after.Incoming) != 1 || after.Incoming[0].ID != offer.ID || after.Incoming[0].Peer != peer || after.Incoming[0].State != fileDone {
		t.Fatalf("expected only the cached completion: %+v", after.Incoming)
	}
	if after.HistoryUnavailable || len(after.History) != 1 || after.History[0] != saved[0] {
		t.Fatalf("duplicate or changed transfer after restart: %+v", after)
	}
	dir := filepath.Join(folder, receivedDirectory)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != offer.Name {
		t.Fatal(entries, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, offer.Name)); err != nil || !bytes.Equal(data, payload) {
		t.Fatal("published bytes changed", err)
	}
}
