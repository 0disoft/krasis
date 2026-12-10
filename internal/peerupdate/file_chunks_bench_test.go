//go:build linux || windows

package peerupdate

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func BenchmarkServeFileChunk(b *testing.B) {
	file, err := os.CreateTemp(b.TempDir(), "chunk-")
	if err != nil {
		b.Fatal(err)
	}
	defer file.Close()
	payload := bytes.Repeat([]byte("x"), fileChunkSize)
	if _, err := file.Write(payload); err != nil {
		b.Fatal(err)
	}
	peer, id := strings.Repeat("a", 64), strings.Repeat("b", 32)
	m := &Manager{files: deviceFiles{out: &fileJob{
		FileTransferJob: FileTransferJob{ID: id, Peer: peer, Bytes: fileChunkSize, State: fileSending},
		resumable:       true, file: file, deadline: time.Now().Add(time.Minute),
	}}}
	authorized := func() bool { return true }
	request := httptest.NewRequestWithContext(b.Context(), http.MethodGet, fileResumeDataPath, nil)
	request.Header.Set(fileOffsetHeader, "0")
	digest := chunkSHA(payload)

	b.ReportAllocs()
	b.SetBytes(fileChunkSize)
	for b.Loop() {
		// Isolate serving costs from pacing and recording the response in memory.
		m.files.nextSendChunk = time.Time{}
		response := &httptest.ResponseRecorder{}
		m.resumeFileHTTP(response, request, peer, id, authorized)
		if response.Code != http.StatusOK || response.Header().Get(fileChunkHashHeader) != digest {
			b.Fatalf("chunk response: status %d, digest %q", response.Code, response.Header().Get(fileChunkHashHeader))
		}
	}
}

func BenchmarkReceiveFileChunk(b *testing.B) {
	m := openFileAgent(b, b.TempDir())
	peer := strings.Repeat("a", 64)
	authorized := func() bool { return true }
	payload := bytes.Repeat([]byte("x"), fileChunkSize+1)
	offer := deviceFileTestOffer(payload)
	m.files.updateFromPeerMode(peer, fileFrame{Offer: &offer}, true)
	if got := m.DecideFile(peer, offer.ID, "ACCEPT", b.TempDir(), authorized); got != "ok" {
		b.Fatal(got)
	}
	chunk, ok := m.files.reserveChunk(peer, offer.ID, 0, true, false)
	if !ok {
		b.Fatal("could not reserve a full receive chunk")
	}
	defer m.files.releaseChunk(true)
	data := payload[:fileChunkSize]
	digest := chunkSHA(data)

	// Measure the same full chunk retry, including the real sync and checkpoint
	// write. The last byte is left uncommitted so promotion is outside the loop.
	b.ReportAllocs()
	b.SetBytes(fileChunkSize)
	for b.Loop() {
		if !m.files.commitChunk(b.Context(), chunk, bytes.NewReader(data), fileChunkSize, digest, authorized) {
			b.Fatal("could not commit chunk")
		}
	}
}
