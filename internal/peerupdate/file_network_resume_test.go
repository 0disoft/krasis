//go:build linux || windows

package peerupdate

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFilePollResumesFromLastVerifiedOffsetAfterConnectionLoss(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodGet} {
		t.Run(method, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			connector := openFileAgentGeneration(t, t.TempDir(), filePacingGeneration)
			listener := openFileAgentGeneration(t, t.TempDir(), filePacingGeneration)
			connectorID, listenerID := strings.Repeat("a", 64), strings.Repeat("b", 64)
			sender, receiver := connector, listener
			senderID, receiverID := connectorID, listenerID
			if method == http.MethodGet {
				sender, receiver = listener, connector
				senderID, receiverID = listenerID, connectorID
			}
			authorized := func() bool { return true }
			handler := listener.handler(connectorID, authorized)
			var disconnect atomic.Bool
			type chunkRequest struct{ method, offset string }
			chunks := make(chan chunkRequest, 8)
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == fileResumeDataPath {
					chunks <- chunkRequest{r.Method, r.Header.Get(fileOffsetHeader)}
					if disconnect.Swap(false) {
						panic(http.ErrAbortHandler) // Close this connection before a reply.
					}
				}
				handler.ServeHTTP(w, r)
			}))
			defer server.Close()
			client := server.Client()
			// A fresh socket makes one deliberately dropped GET observable to the poller.
			client.Transport.(*http.Transport).DisableKeepAlives = true
			var pacing filePacing
			poll := func() {
				connector.pollDeviceFiles(ctx, client, client, server.URL, listenerID,
					connector.files.frameMode(listenerID, true, ""), true, &pacing, authorized)
				connector.workers.Wait()
			}
			expectChunk := func(offset int64) {
				t.Helper()
				select {
				case got := <-chunks:
					if got != (chunkRequest{method, strconv.FormatInt(offset, 10)}) {
						t.Fatalf("chunk request = %+v, want %s at %d", got, method, offset)
					}
				default:
					t.Fatalf("no %s chunk requested at %d", method, offset)
				}
			}
			expectVerified := func(id string, offset int64) {
				t.Helper()
				receipt := receiver.files.frameMode(senderID, true, id).Receipt
				if receipt == nil || receipt.ID != id || receipt.State != fileAccepted ||
					receipt.Offset == nil || *receipt.Offset != offset {
					t.Fatalf("receipt = %+v, want verified offset %d", receipt, offset)
				}
			}
			sender.observePeer(receiverID, PeerInfo{Protocol: 2, Generation: FileResumeGeneration,
				Features: PeerCapabilities{DeviceFiles: true, DeviceFileResume: true}})
			data := append(bytes.Repeat([]byte("A"), fileChunkSize), []byte("tail after interruption")...)
			source := filepath.Join(t.TempDir(), "source.txt")
			if err := os.WriteFile(source, data, 0600); err != nil {
				t.Fatal(err)
			}
			if got := sender.OfferFile(ctx, receiverID, source, authorized); got != "ok" {
				t.Fatal(got)
			}
			job := sender.FileTransfersWithProgress().Outgoing
			if job == nil {
				t.Fatal("successful offer did not create an outgoing job")
			}
			folder := t.TempDir()
			poll()
			if got := receiver.DecideFile(senderID, job.ID, "ACCEPT", folder, authorized); got != "ok" {
				t.Fatal(got)
			}
			poll()
			expectChunk(0)
			expectVerified(job.ID, fileChunkSize)

			sender.files.updateFromPeerMode(receiverID, receiver.files.frameMode(senderID, true, job.ID), true)
			waitForChunkPacing(sender, receiver)
			disconnect.Store(true)
			poll()
			expectChunk(fileChunkSize)
			expectVerified(job.ID, fileChunkSize)
			view := connector.FileTransfersWithProgress()
			affected := view.Outgoing
			if method == http.MethodGet {
				affected = &view.Incoming[0]
			}
			if affected == nil || affected.Link != fileWaitingLink || affected.Verified == nil || *affected.Verified != fileChunkSize {
				t.Fatalf("link loss did not preserve the verified position: %+v", affected)
			}
			saved := filepath.Join(folder, receivedDirectory, job.Name)
			if _, err := os.Stat(saved); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("destination was published during the interruption: %v", err)
			}
			waitForChunkPacing(sender, receiver)
			poll()
			expectChunk(fileChunkSize)
			poll() // Exchange the receiver's terminal receipt.
			if got := sender.FileTransfersWithProgress().Outgoing; got == nil || got.ID != job.ID || got.State != fileDone {
				t.Fatalf("sender did not confirm completion after retry: %+v", got)
			}
			if got, err := os.ReadFile(saved); err != nil || !bytes.Equal(got, data) {
				t.Fatal("saved file differs from source", err)
			}
		})
	}
}

func waitForChunkPacing(sender, receiver *Manager) {
	sender.files.mu.Lock()
	sendAt := sender.files.nextSendChunk
	sender.files.mu.Unlock()
	receiver.files.mu.Lock()
	receiveAt := receiver.files.nextReceiveChunk
	receiver.files.mu.Unlock()
	time.Sleep(max(time.Until(sendAt), time.Until(receiveAt)))
}
