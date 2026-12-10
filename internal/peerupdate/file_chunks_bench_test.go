//go:build linux || windows

package peerupdate

import (
	"bytes"
	"strings"
	"testing"
)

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
