package peerupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
)

const (
	fileResumeControlPath = "/v2/device-file"
	fileResumeDataPath    = "/v2/device-file/data"
	fileOffsetHeader      = "X-Krasis-File-Offset"
	fileChunkHashHeader   = "X-Krasis-Chunk-SHA256"
	fileVerifyTimeout     = 75 * time.Second
	fileChunkTimeout      = 5 * time.Second
)

var fullFileChunks = sync.Pool{New: func() any { return new([fileChunkSize]byte) }}

func releaseFullFileChunk(buffer *[fileChunkSize]byte) {
	clear(buffer[:])
	fullFileChunks.Put(buffer)
}

type fileChunk struct {
	boost  bool
	job    *fileJob
	file   *os.File
	dir    *securefs.Directory
	offset int64
	size   int64
}

func (f *deviceFiles) reserveChunk(peer, id string, offset int64, receive, fast bool) (fileChunk, bool) {
	return f.reservePacedChunk(peer, id, offset, receive, fast, false)
}
func (f *deviceFiles) reservePacedChunk(peer, id string, offset int64, receive, fast, boost bool) (fileChunk, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := f.out
	boostNext := &f.nextBoostSendChunk
	busy, next, fastNext := &f.sendingChunk, &f.nextSendChunk, &f.nextFastSendChunk
	if receive {
		j = f.in[peer]
		boostNext = &f.nextBoostReceiveChunk
		busy, next, fastNext = &f.receivingChunk, &f.nextReceiveChunk, &f.nextFastReceiveChunk
	}
	now := time.Now()
	availableAt := *next
	if fast {
		availableAt = *fastNext
		if boost {
			availableAt = *boostNext
		}
	}
	if f.closed || f.maintenance.Load() || *busy || now.Before(availableAt) || j == nil ||
		j.Peer != peer || j.ID != id || !j.resumable || !now.Before(j.deadline) ||
		offset != j.offset || offset < 0 || offset > j.Bytes {
		return fileChunk{}, false
	}
	if receive {
		if !j.acceptedReceive() || !j.checkpoint || j.dir == nil {
			return fileChunk{}, false
		}
		j.State = fileReading
	} else if j.State != fileSending || j.file == nil {
		return fileChunk{}, false
	}
	size := min(j.Bytes-offset, fileChunkSize)
	*busy = true
	gap := time.Duration(size) * time.Second / fileBytesPerSecond
	*next, *fastNext = now.Add(gap), now.Add(gap/2)
	*boostNext = now.Add(gap / 4)
	return fileChunk{boost: fast && boost, job: j, file: j.file, dir: j.dir, offset: offset, size: size}, true
}

func (f *deviceFiles) releaseChunk(receive bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if receive {
		f.receivingChunk = false
	} else {
		f.sendingChunk = false
	}
}

func (c fileChunk) read(ctx context.Context, authorized func() bool) ([]byte, error) {
	data := make([]byte, c.size)
	return data, c.readInto(ctx, data, authorized)
}

func (c fileChunk) readInto(ctx context.Context, data []byte, authorized func() bool) error {
	source := &fileContextReader{Context: ctx, Reader: io.NewSectionReader(c.file, c.offset, c.size), authorized: authorized}
	_, err := io.ReadFull(source, data)
	return err
}

func chunkSHA(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

// Receiving a short or invalid body does not change the checkpoint. The next
// authenticated exchange requests the same chunk from the peer.
func (f *deviceFiles) commitChunk(ctx context.Context, c fileChunk, source io.Reader, size int64, digest string, authorized func() bool) bool {
	if size != c.size || !validID(digest, 64) || !authorized() {
		return false
	}
	reader := &fileContextReader{Context: ctx, Reader: source, authorized: authorized}
	var data []byte
	if size == fileChunkSize {
		buffer := fullFileChunks.Get().(*[fileChunkSize]byte)
		data = buffer[:]
		defer releaseFullFileChunk(buffer)
	} else {
		data = make([]byte, size)
	}
	if _, err := io.ReadFull(reader, data); err != nil {
		f.fileLinkFailed(c.job.Peer, c.job.ID)
		return false
	}
	var extra [1]byte
	if _, err := io.ReadFull(reader, extra[:]); err != io.EOF || chunkSHA(data) != digest || !authorized() {
		return false
	}
	j := c.job
	part, err := c.dir.OpenReadWrite(receivePartName(j.ID))
	if err != nil {
		f.failChunk(c)
		return false
	}
	if err = peercredentials.ValidateSecurityFileHandle(part); err == nil && size > 0 {
		_, err = part.WriteAt(data, c.offset)
	}
	next := c.offset + size
	if err == nil {
		err = part.Sync()
	}
	if err = errors.Join(err, part.Close()); err != nil {
		f.failChunk(c)
		return false
	}

	f.mu.Lock()
	if f.closed || f.in[j.Peer] != j || j.State != fileReading || ctx.Err() != nil || !authorized() {
		f.mu.Unlock()
		return false
	}
	if next != c.offset && f.saveCheckpoint(receiveCheckpointName, j, next) != nil {
		// Keep advertising the previous checkpoint. A retry overwrites the
		// uncommitted bytes at the same offset and syncs them again.
		f.mu.Unlock()
		return false
	}
	j.offset = next
	j.linkFailed, j.resuming = false, false
	f.mu.Unlock()
	if next != j.Bytes {
		return true
	}
	return f.promoteChunkedFile(ctx, c, authorized)
}

func (f *deviceFiles) failChunk(c fileChunk) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if j := c.job; f.in[j.Peer] == j && j.State == fileReading {
		f.finishIncoming(j, fileFailed)
	}
}

func (f *deviceFiles) promoteChunkedFile(ctx context.Context, c fileChunk, authorized func() bool) bool {
	j := c.job
	partName := receivePartName(j.ID)
	file, err := c.dir.Open(partName)
	if err == nil {
		err = errors.Join(checkFileHash(ctx, file, j.offer), file.Close())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.in[j.Peer] != j || j.State != fileReading || ctx.Err() != nil || !authorized() {
		return false
	}
	if err == nil {
		err = c.dir.PromoteNoReplace(partName, j.Name)
	}
	if err != nil {
		f.finishIncoming(j, fileFailed)
		return false
	}
	f.finishIncoming(j, fileDone)
	return true
}

func (m *Manager) resumeFileHTTP(w http.ResponseWriter, r *http.Request, peer, id string, authorized func() bool) {
	receive := r.Method == http.MethodPost
	if r.Method != http.MethodGet && !receive {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	offset, err := strconv.ParseInt(r.Header.Get(fileOffsetHeader), 10, 64)
	if err != nil || offset < 0 || !authorized() ||
		receive && (r.Header.Get("Content-Type") != "application/octet-stream" || r.ContentLength < 0 || r.ContentLength > fileChunkSize) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	fast := r.Header.Get(filePacingHeader) == filePacingFast && m.canAccelerateFiles(peer)
	c, ok := m.files.reservePacedChunk(peer, id, offset, receive, fast, fast && r.Header.Get(fileBoostHeader) == "1" && m.LargeFiles(peer))
	if !ok {
		w.WriteHeader(http.StatusConflict)
		return
	}
	defer m.files.releaseChunk(receive)
	if c.job.offer.extended() && !m.LargeFiles(peer) {
		w.WriteHeader(http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), c.timeout())
	defer cancel()
	if receive {
		// The server read deadline also bounds a reader blocked in a body Read.
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(fileChunkTimeout))
		if !m.files.commitChunk(ctx, c, r.Body, r.ContentLength, r.Header.Get(fileChunkHashHeader), authorized) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var data []byte
	if c.size == fileChunkSize {
		buffer := fullFileChunks.Get().(*[fileChunkSize]byte)
		data = buffer[:]
		defer releaseFullFileChunk(buffer)
	} else {
		data = make([]byte, c.size)
	}
	if err := c.readInto(ctx, data, authorized); err != nil || !authorized() {
		w.WriteHeader(http.StatusConflict)
		return
	}
	w.Header().Set(fileChunkHashHeader, chunkSHA(data))
	w.Header().Set("Content-Length", strconv.FormatInt(c.size, 10))
	w.Header().Set("Content-Type", "application/octet-stream")
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(fileChunkTimeout))
	_, _ = w.Write(data)
}

func (m *Manager) scheduleResumeChunks(ctx context.Context, client *http.Client, origin, peer string, local, remote *fileReceipt, fast, boost bool, authorized func() bool) {
	for _, request := range []struct {
		receipt *fileReceipt
		receive bool
	}{{local, true}, {remote, false}} {
		r := request.receipt
		if r == nil || r.Offset == nil || !authorized() || !m.admitAuxiliaryRequest() {
			continue
		}
		c, ok := m.files.reservePacedChunk(peer, r.ID, *r.Offset, request.receive, fast, boost)
		if !ok {
			m.workers.Done()
			continue
		}
		go func() {
			defer m.workers.Done()
			defer m.files.releaseChunk(request.receive)
			m.exchangeChunk(ctx, client, origin, c, request.receive, fast, authorized)
		}()
	}
}

// The transport can keep reading after Client.Do returns. It owns the
// buffer until Body.Close, which may run concurrently with Read.
type uploadChunkBody struct {
	mu     sync.Mutex
	buffer *[fileChunkSize]byte
	offset int
}

func (b *uploadChunkBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buffer == nil {
		return 0, io.ErrClosedPipe
	}
	if b.offset == len(b.buffer) {
		return 0, io.EOF
	}
	n := copy(p, b.buffer[b.offset:])
	b.offset += n
	return n, nil
}

func (b *uploadChunkBody) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buffer != nil {
		releaseFullFileChunk(b.buffer)
		b.buffer = nil
	}
	return nil
}

func (m *Manager) exchangeChunk(ctx context.Context, client *http.Client, origin string, c fileChunk, receive, fast bool, authorized func() bool) {
	if fast && !m.canAccelerateFiles(c.job.Peer) {
		return
	}
	if c.job.offer.extended() && !m.LargeFiles(c.job.Peer) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	method := http.MethodGet
	var body io.Reader
	var pooled *uploadChunkBody
	var digest string
	if !receive {
		method = http.MethodPost
		if c.size == fileChunkSize {
			pooled = &uploadChunkBody{buffer: fullFileChunks.Get().(*[fileChunkSize]byte)}
			if err := c.readInto(ctx, pooled.buffer[:], authorized); err != nil {
				pooled.Close()
				return
			}
			body, digest = pooled, chunkSHA(pooled.buffer[:])
		} else {
			data, err := c.read(ctx, authorized)
			if err != nil {
				return
			}
			body, digest = bytes.NewReader(data), chunkSHA(data)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, origin+fileResumeDataPath, body)
	if err != nil || !authorized() {
		if pooled != nil {
			pooled.Close()
		}
		return
	}
	if pooled != nil {
		req.ContentLength = c.size
	}
	req.Header.Set(deviceFileIDHeader, c.job.ID)
	req.Header.Set(fileOffsetHeader, strconv.FormatInt(c.offset, 10))
	if fast {
		req.Header.Set(filePacingHeader, filePacingFast)
		if c.boost {
			req.Header.Set(fileBoostHeader, "1")
		}
	}
	if !receive {
		req.Header.Set(fileChunkHashHeader, digest)
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	response, err := client.Do(req)
	if err != nil {
		m.files.fileLinkFailed(c.job.Peer, c.job.ID)
		return
	}
	defer response.Body.Close()
	if receive && response.StatusCode == http.StatusOK {
		m.files.commitChunk(ctx, c, response.Body, response.ContentLength, response.Header.Get(fileChunkHashHeader), authorized)
	}
}

func (c fileChunk) timeout() time.Duration {
	if c.job.Bytes > LegacyFileBytes && c.offset+c.size == c.job.Bytes {
		return fileVerifyTimeout
	}
	return fileChunkTimeout
}
