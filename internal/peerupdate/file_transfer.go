package peerupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
)

const (
	FileTransferGeneration    = 600
	receivedHistoryGeneration = 601
	MaxDeviceFileBytes        = 64 << 20
	fileOfferLifetime         = 4 * time.Minute
	maxIncomingFileOffers     = 16

	fileWaiting  = "WAITING"
	fileAccepted = "ACCEPTED"
	fileSending  = "SENDING"
	fileReading  = "RECEIVING"
	fileDone     = "COMPLETED"
	fileDeclined = "DECLINED"
	fileFailed   = "FAILED"
	fileExpired  = "EXPIRED"
	fileCanceled = "CANCELED"
)

type FileOffer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

func (o FileOffer) valid() bool {
	return validID(o.ID, 32) && validDeviceFileName(o.Name) &&
		o.Bytes >= 0 && o.Bytes <= MaxDeviceFileBytes && validID(o.SHA256, 64)
}

func validDeviceFileName(name string) bool {
	return !strings.ContainsRune(name, '/') && validClipboardFilePath(name) &&
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0
}

type FileTransferJob struct {
	ID        string `json:"id"`
	Peer      string `json:"peer"`
	Name      string `json:"name"`
	Bytes     int64  `json:"bytes"`
	State     string `json:"state"`
	Directory string `json:"directory,omitempty"`
}

type FileTransfers struct {
	Outgoing           *FileTransferJob  `json:"outgoing,omitempty"`
	Incoming           []FileTransferJob `json:"incoming,omitempty"`
	History            []ReceivedFile    `json:"history,omitempty"`
	HistoryUnavailable bool              `json:"historyUnavailable,omitempty"`
}

type fileJob struct {
	FileTransferJob
	offer FileOffer
	timer *time.Timer
	until time.Time
	file  *os.File
	dir   *securefs.Directory
}

type deviceFiles struct {
	mu        sync.Mutex
	closed    bool
	preparing bool
	receiving bool
	out       *fileJob
	in        map[string]*fileJob
	history   receivedHistory
}

func (f *deviceFiles) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.out != nil {
		f.out.finish(fileCanceled)
	}
	for _, job := range f.in {
		if job.active() {
			f.finishIncoming(job, fileCanceled)
		}
	}
	if f.history.directory != nil {
		_ = f.history.directory.Close()
	}
}

func (f *deviceFiles) finishIncoming(j *fileJob, state string) {
	j.finish(state)
	f.history.record(j.FileTransferJob)
}

func (j *fileJob) finish(state string) {
	j.State = state
	j.until = time.Now().Add(fileOfferLifetime)
	j.timer.Stop()
	if j.file != nil {
		_ = j.file.Close()
		j.file = nil
	}
	if j.dir != nil {
		_ = j.dir.Close()
		j.dir = nil
	}
}

func (j *fileJob) active() bool {
	switch j.State {
	case fileWaiting, fileAccepted, fileSending, fileReading:
		return true
	}
	return false
}

func (f *deviceFiles) newJob(peer, state string, offer FileOffer, incoming bool) *fileJob {
	j := &fileJob{FileTransferJob: FileTransferJob{ID: offer.ID, Peer: peer, Name: offer.Name, Bytes: offer.Bytes, State: state}, offer: offer}
	j.timer = time.AfterFunc(fileOfferLifetime, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if j.active() {
			if incoming {
				f.finishIncoming(j, fileExpired)
			} else {
				j.finish(fileExpired)
			}
		}
	})
	return j
}

func (f *deviceFiles) prune() {
	now := time.Now()
	for peer, job := range f.in {
		if !job.active() && now.After(job.until) {
			delete(f.in, peer)
		}
	}
}

func (m *Manager) FileTransfers() FileTransfers {
	return m.fileTransfers(false)
}

func (m *Manager) FileTransfersWithHistory() FileTransfers {
	return m.fileTransfers(true)
}

func (m *Manager) fileTransfers(includeHistory bool) FileTransfers {
	f := &m.files
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prune()
	var result FileTransfers
	if includeHistory {
		result.History = append([]ReceivedFile(nil), f.history.items...)
		result.HistoryUnavailable = f.history.unsaved || f.history.blocked
	}
	if f.out != nil {
		value := f.out.FileTransferJob
		result.Outgoing = &value
	}
	for _, j := range f.in {
		result.Incoming = append(result.Incoming, j.FileTransferJob)
	}
	sort.Slice(result.Incoming, func(i, j int) bool { return result.Incoming[i].Peer < result.Incoming[j].Peer })
	return result
}

func (m *Manager) OfferFile(ctx context.Context, peer, source string, authorized func() bool) string {
	if !m.InspectWorkspace(peer, time.Now()).Capabilities.DeviceFiles {
		return "peer_unavailable"
	}
	if !validID(peer, 64) || !filepath.IsAbs(source) || !validDeviceFileName(filepath.Base(source)) {
		return "invalid_file"
	}
	f := &m.files
	f.mu.Lock()
	if f.closed || f.preparing || (f.out != nil && f.out.active()) {
		f.mu.Unlock()
		return "busy"
	}
	f.preparing = true
	f.mu.Unlock()

	file, offer, code := prepareDeviceFile(ctx, source)
	defer func() {
		if file != nil {
			_ = file.Close()
		}
	}()
	permitted := ctx.Err() == nil && authorized()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.preparing = false
	if !permitted || f.closed {
		return "unavailable"
	}
	if code != "ok" {
		return code
	}
	f.out = f.newJob(peer, fileWaiting, offer, false)
	f.out.file, file = file, nil
	return "ok"
}

func prepareDeviceFile(ctx context.Context, path string) (*os.File, FileOffer, string) {
	var offer FileOffer
	dir, err := securefs.OpenReadDirectory(filepath.Dir(path))
	if err != nil {
		return nil, offer, "invalid_file"
	}
	defer dir.Close()
	file, err := dir.Open(filepath.Base(path))
	if err != nil {
		return nil, offer, "invalid_file"
	}
	fail := func(code string) (*os.File, FileOffer, string) {
		_ = file.Close()
		return nil, offer, code
	}
	before, err := file.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return fail("invalid_file")
	}
	if before.Size() > MaxDeviceFileBytes {
		return fail("file_too_large")
	}
	hash := sha256.New()
	n, err := io.Copy(hash, &fileContextReader{Context: ctx, Reader: io.NewSectionReader(file, 0, before.Size())})
	after, statErr := file.Stat()
	if err != nil || statErr != nil || n != before.Size() || after.Size() != before.Size() || after.ModTime() != before.ModTime() {
		return fail("invalid_file")
	}
	offer = FileOffer{ID: randomID(), Name: filepath.Base(path), Bytes: before.Size(), SHA256: hex.EncodeToString(hash.Sum(nil))}
	return file, offer, "ok"
}

type fileContextReader struct {
	context.Context
	io.Reader
	authorized func() bool
	nextCheck  time.Time
}

func (r *fileContextReader) Read(p []byte) (int, error) {
	if err := r.Err(); err != nil {
		return 0, err
	}
	if now := time.Now(); r.authorized != nil && !now.Before(r.nextCheck) {
		if !r.authorized() {
			return 0, ErrDenied
		}
		r.nextCheck = now.Add(time.Second)
	}
	return r.Reader.Read(p)
}

const receivedDirectory = "Krasis Received"

func openReceivedDirectory(folder string) (*securefs.Directory, string, error) {
	if !filepath.IsAbs(folder) {
		return nil, "", securefs.ErrUnsafePath
	}
	parent, err := securefs.OpenDirectory(folder)
	if err != nil {
		return nil, "", err
	}
	defer parent.Close()
	path := filepath.Join(folder, receivedDirectory)
	dir, err := parent.CreateDirectory(receivedDirectory, 0700)
	if errors.Is(err, os.ErrExist) {
		dir, err = securefs.OpenDirectory(path)
		if err == nil {
			err = peercredentials.ValidateSecurityDirectoryHandle(dir.Handle())
		}
	} else if err == nil {
		err = peercredentials.ProtectSecurityDirectoryHandle(dir.Handle())
	}
	if err != nil {
		dir.Close()
		return nil, "", err
	}
	return dir, path, nil
}

func (m *Manager) DecideFile(peer, id, action, folder string, authorized func() bool) string {
	f := &m.files
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || !authorized() {
		return "unavailable"
	}
	if action == "CANCEL" {
		if f.out == nil || f.out.Peer != peer || f.out.ID != id || f.out.State != fileWaiting {
			return "stale_offer"
		}
		f.out.finish(fileCanceled)
		return "ok"
	}
	j := f.in[peer]
	if j == nil || j.ID != id || j.State != fileWaiting {
		return "stale_offer"
	}
	switch action {
	case "DECLINE":
		f.finishIncoming(j, fileDeclined)
		return "ok"
	case "ACCEPT":
		if f.receiving {
			return "busy"
		}
		for _, next := range f.in {
			if next.State == fileAccepted {
				return "busy"
			}
		}
		dir, path, err := openReceivedDirectory(folder)
		if err != nil {
			return "unsafe_folder"
		}
		if !authorized() {
			_ = dir.Close()
			return "unavailable"
		}
		j.dir, j.Directory, j.State = dir, path, fileAccepted
		return "ok"
	}
	return "unavailable"
}

func (f *deviceFiles) beginFileSend(peer, id string) (io.Reader, int64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := f.out
	if f.closed || j == nil || j.Peer != peer || j.ID != id || j.State != fileAccepted {
		return nil, 0, false
	}
	j.State = fileSending
	return io.NewSectionReader(j.file, 0, j.Bytes), j.Bytes, true
}

func (f *deviceFiles) beginFileReceive(peer, id string) (*fileJob, *securefs.Directory) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := f.in[peer]
	if f.closed || f.receiving || j == nil || j.ID != id || j.State != fileAccepted {
		return nil, nil
	}
	dir := j.dir
	j.State, j.dir, f.receiving = fileReading, nil, true
	return j, dir
}

func (f *deviceFiles) receiveFile(ctx context.Context, j *fileJob, dir *securefs.Directory, source io.Reader, size int64, authorized func() bool) bool {
	defer func() {
		_ = dir.Close()
		f.mu.Lock()
		defer f.mu.Unlock()
		f.receiving = false
		if j.State == fileReading {
			f.finishIncoming(j, fileFailed)
		}
	}()
	if size != j.offer.Bytes || ctx.Err() != nil || !authorized() {
		return false
	}
	file, temp, err := dir.CreateTemporary(".krasis-incoming-", 0600)
	if err != nil {
		return false
	}
	defer dir.Remove(temp)
	hash := sha256.New()
	err = peercredentials.ProtectSecurityFileHandle(file)
	if err == nil {
		n, copyErr := io.Copy(io.MultiWriter(file, hash), &fileContextReader{Context: ctx, Reader: io.LimitReader(source, size+1), authorized: authorized})
		if copyErr != nil || n != size || hex.EncodeToString(hash.Sum(nil)) != j.offer.SHA256 {
			err = ErrDenied
		} else {
			err = file.Sync()
		}
	}
	if errors.Join(err, file.Close()) != nil {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed && j.State == fileReading && ctx.Err() == nil && authorized() &&
		dir.PromoteNoReplace(temp, j.offer.Name) == nil {
		f.finishIncoming(j, fileDone)
		return true
	}
	return false
}
