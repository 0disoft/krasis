//go:build linux || windows

package peerupdate

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"testing"
)

func BenchmarkUploadFileChunk(b *testing.B) {
	file, err := os.CreateTemp(b.TempDir(), "upload")
	if err != nil {
		b.Fatal(err)
	}
	defer file.Close()
	data := bytes.Repeat([]byte("a"), fileChunkSize)
	if _, err = file.Write(data); err != nil {
		b.Fatal(err)
	}
	hash := chunkSHA(data)
	client := &http.Client{Transport: batchTestTransport{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil || n != fileChunkSize || r.ContentLength != fileChunkSize || r.Header.Get(fileChunkHashHeader) != hash {
			b.Fatal("bad upload", n, err)
		}
		w.WriteHeader(http.StatusNoContent)
	})}}
	m := &Manager{}
	chunk := fileChunk{file: file, size: fileChunkSize, job: &fileJob{}}
	b.SetBytes(fileChunkSize)
	for b.Loop() {
		m.exchangeChunk(b.Context(), client, "https://test", chunk, false, false, func() bool { return true })
	}
}

type delayedChunkTransport struct{ body io.ReadCloser }

func (t *delayedChunkTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.body = r.Body
	return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
}

func TestUploadChunkBodyOutlivesExchange(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "source")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data := bytes.Repeat([]byte("z"), fileChunkSize)
	if _, err = file.Write(data); err != nil {
		t.Fatal(err)
	}
	transport := new(delayedChunkTransport)
	chunk := fileChunk{file: file, size: fileChunkSize, job: &fileJob{}}
	new(Manager).exchangeChunk(t.Context(), &http.Client{Transport: transport}, "https://test", chunk, false, false, func() bool { return true })
	if transport.body == nil {
		t.Fatal("request not sent")
	}
	defer transport.body.Close()
	got, err := io.ReadAll(transport.body)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("transport lost its buffer after Do returned", err)
	}
	if err := transport.body.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := transport.body.Read(make([]byte, 1)); err != io.ErrClosedPipe {
		t.Fatal("read after buffer release", err)
	}
}
