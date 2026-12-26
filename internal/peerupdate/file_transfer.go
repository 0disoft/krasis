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
	"sync/atomic"
	"time"
	"unicode"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/peerupdate/filetransfer"
	"github.com/0disoft/krasis/internal/securefs"
)

const (
	FileTransferGeneration    = 600
	receivedHistoryGeneration = 601
	LegacyFileBytes           = 64 << 20
	MaxDeviceFileBytes        = 1 << 30
	LargeFileGeneration       = 626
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
	Folder string `json:"folder,omitempty"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

func (o FileOffer) valid() bool {
	return validFolderName(o.Folder, o.Name) && validID(o.ID, 32) && validDeviceFileName(o.Name) &&
		o.Bytes >= 0 && o.Bytes <= MaxDeviceFileBytes && validID(o.SHA256, 64)
}

func validDeviceFileName(name string) bool {
	return !strings.ContainsRune(name, '/') && validClipboardFilePath(name) &&
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0
}

type FileTransferJob struct {
	ResumeSeconds int64  `json:"resumeSeconds,omitempty"`
	ID            string `json:"id"`
	Peer          string `json:"peer"`
	Name          string `json:"name"`
	Bytes         int64  `json:"bytes"`
	State         string `json:"state"`
	Directory     string `json:"directory,omitempty"`
	Verified      *int64 `json:"verified,omitempty"`
	Link          string `json:"link,omitempty"`
}

type FileTransfers struct {
	Outgoing           *FileTransferJob   `json:"outgoing,omitempty"`
	Incoming           []FileTransferJob  `json:"incoming,omitempty"`
	History            []ReceivedFile     `json:"history,omitempty"`
	HistoryUnavailable bool               `json:"historyUnavailable,omitempty"`
	Queue              *FileQueueView     `json:"queue,omitempty"`
	Batch              *IncomingFileBatch `json:"batch,omitempty"`
}

type fileJob struct {
	FileTransferJob
	offer                FileOffer
	timer                *time.Timer
	until                time.Time
	file                 *os.File
	dir                  *securefs.Directory
	resumable            bool
	checkpoint           bool
	deadline             time.Time
	offset               int64
	lastControl          time.Time
	linkFailed, resuming bool
}

type deviceFiles struct {
	recipientWait, batchWait                  filetransfer.Wait
	queueWake                                 chan struct{}
	mu                                        sync.Mutex
	closed                                    bool
	preparing                                 bool
	receiving                                 bool
	out                                       *fileJob
	in                                        map[string]*fileJob
	history                                   receivedHistory
	queue                                     fileQueue
	batchOut                                  sendFileBatch
	batchIn                                   receiveFileBatch
	batchSendBlocked, batchReceiveBlocked     bool
	resumeReady                               bool
	pendingReceiveCompletion                  *FileTransferJob
	pendingSendCompletion                     bool
	pendingBatchCompletion                    bool
	maintenance                               atomic.Bool
	sendingChunk, receivingChunk              bool
	nextSendChunk, nextReceiveChunk           time.Time
	nextFastSendChunk, nextFastReceiveChunk   time.Time
	nextBoostSendChunk, nextBoostReceiveChunk time.Time
}

func (f *deviceFiles) close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.out != nil && f.out.active() {
		if f.out.resumable {
			f.out.release()
		} else {
			f.finishOutgoing(f.out, fileCanceled)
		}
	}
	for _, job := range f.in {
		if job.active() {
			if job.checkpoint {
				job.release()
			} else {
				f.finishIncoming(job, fileCanceled)
			}
		}
	}
	if f.history.directory != nil {
		err := f.history.retryWrite()
		return errors.Join(err, f.history.directory.Close())
	}
	return nil
}

func (f *deviceFiles) finishIncoming(j *fileJob, state string) {
	result := j.FileTransferJob
	result.State = state
	f.history.record(result)
	switch {
	case j.checkpoint && state == fileDone:
		if !f.clearCompletedReceiveCheckpoint() {
			f.pendingReceiveCompletion = &result
		}
	case j.checkpoint:
		f.discardReceiveCheckpoint(j)
	}
	j.finish(state)
}

func (f *deviceFiles) discardReceiveCheckpoint(j *fileJob) {
	if err := f.history.directory.Remove(receiveCheckpointName); err != nil && !errors.Is(err, os.ErrNotExist) {
		f.resumeReady = false
		return
	}
	if j.dir != nil {
		_ = j.dir.Remove(receivePartName(j.ID))
	}
}

func (f *deviceFiles) clearCompletedReceiveCheckpoint() bool {
	if f.history.unsaved || f.history.blocked {
		return false
	}
	err := f.history.directory.Remove(receiveCheckpointName)
	return err == nil || errors.Is(err, os.ErrNotExist)
}

// Reconcile a promoted file before a new resumable job can replace its
// checkpoint. The caller holds mu and has checked that the manager is open.
func (f *deviceFiles) readyForResumableFile() bool {
	if !f.resumeReady || f.pendingReceiveCompletion == nil {
		return f.resumeReady
	}
	if f.history.blocked {
		return false
	}
	f.history.record(*f.pendingReceiveCompletion)
	if !f.clearCompletedReceiveCheckpoint() {
		return false
	}
	f.pendingReceiveCompletion = nil
	return true
}

func (f *deviceFiles) finishOutgoing(j *fileJob, state string) {
	j.finish(state)
	if !f.finishQueueFile(j.ID, state, "") && j.resumable && state == fileDone {
		// Preserve the original identity so a restart can collect the receipt again.
		f.pendingSendCompletion = true
		return
	}
	if j.resumable {
		f.clearSendCheckpoint(j.ID)
	}
}

func (f *deviceFiles) clearSendCheckpoint(id string) {
	if err := f.history.directory.Remove(sendCheckpointName); err == nil || errors.Is(err, os.ErrNotExist) {
		_ = f.history.directory.Remove(sendSpoolName(id))
	} else {
		f.resumeReady = false
	}
}

func (j *fileJob) finish(state string) {
	j.State = state
	j.until = time.Now().Add(fileOfferLifetime)
	j.release()
}

func (j *fileJob) release() {
	if j.timer != nil {
		j.timer.Stop()
	}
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

func terminalFileState(state string) bool {
	switch state {
	case fileDone, fileDeclined, fileFailed, fileExpired, fileCanceled:
		return true
	default:
		return false
	}
}

func (j *fileJob) acceptedReceive() bool {
	return j.State == fileAccepted || j.State == fileReading
}

func (f *deviceFiles) hasAcceptedReceive() bool {
	for _, job := range f.in {
		if job.acceptedReceive() {
			return true
		}
	}
	return false
}

func (f *deviceFiles) newJob(peer, state string, offer FileOffer, incoming, resumable bool, deadline time.Time) *fileJob {
	if deadline.IsZero() {
		deadline = time.Now().Add(fileOfferLifetime)
		if resumable {
			deadline = time.Now().Add(offer.lifetime())
		}
	}
	j := &fileJob{
		FileTransferJob: FileTransferJob{ID: offer.ID, Peer: peer, Name: offer.Name, Bytes: offer.Bytes, State: state},
		offer:           offer, resumable: resumable, deadline: deadline,
	}
	j.timer = time.AfterFunc(time.Until(deadline), func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.closed || !j.active() {
			return
		}
		if incoming {
			f.finishIncoming(j, fileExpired)
		} else {
			f.finishOutgoing(j, fileExpired)
		}
	})
	return j
}

func (j *fileJob) view(progress, showLink bool, now time.Time) FileTransferJob {
	result := j.FileTransferJob
	if progress && j.resumable {
		offset := j.offset
		result.Verified = &offset
		if j.active() && !j.deadline.IsZero() {
			result.ResumeSeconds = max(0, int64(j.deadline.Sub(now)/time.Second))
		}
		if showLink && j.waitingForLink(now) {
			result.Link = fileWaitingLink
		} else if showLink && j.resuming && (j.State == fileSending || j.acceptedReceive()) {
			result.Link = fileResuming
		}
	}
	return result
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
	return m.fileTransfers(false, false, false, false)
}

func (m *Manager) FileTransfersWithHistory() FileTransfers {
	return m.fileTransfers(true, false, false, false)
}

func (m *Manager) FileTransfersWithProgress() FileTransfers {
	return m.fileTransfers(true, true, false, false)
}

func (m *Manager) FileTransfersWithQueue(progress bool) FileTransfers {
	return m.fileTransfers(progress, progress, true, false)
}

func (m *Manager) FileTransfersWithBatch(progress bool) FileTransfers {
	return m.fileTransfers(progress, progress, true, true)
}

func (m *Manager) fileTransfers(includeHistory, includeProgress, includeQueue, includeBatch bool) FileTransfers {
	f := &m.files
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prune()
	var result FileTransfers
	if includeQueue && m.generation >= FileQueueGeneration {
		result.Queue = f.queue.view()
		if m.generation >= MultiFileGeneration {
			result.Queue.MaxRecipients = MaxFileRecipients
		}
	}
	showLink, now := m.generation >= filePacingGeneration, time.Now()
	if includeBatch && m.generation >= FileBatchGeneration {
		result.Batch = f.batchIn.view(now)
	}
	if includeHistory {
		result.History = append([]ReceivedFile(nil), f.history.items...)
		result.HistoryUnavailable = f.history.unsaved || f.history.blocked
	}
	if f.out != nil {
		value := f.out.view(includeProgress, showLink, now)
		result.Outgoing = &value
	}
	for _, j := range f.in {
		result.Incoming = append(result.Incoming, j.view(includeProgress, showLink, now))
	}
	sort.Slice(result.Incoming, func(i, j int) bool { return result.Incoming[i].Peer < result.Incoming[j].Peer })
	return result
}

func (m *Manager) OfferFile(ctx context.Context, peer, source string, authorized func() bool) string {
	return m.offerFile(ctx, peer, source, nil, nil, authorized)
}

func (m *Manager) offerFile(ctx context.Context, peer, source string, queued *queuedFile, batchFile *FileOffer, authorized func() bool) string {
	caps := m.InspectWorkspace(peer, time.Now()).Capabilities
	if !caps.DeviceFiles {
		return "peer_unavailable"
	}
	if !validID(peer, 64) || !filepath.IsAbs(source) || !validDeviceFileName(filepath.Base(source)) {
		return "invalid_file"
	}
	f := &m.files
	f.mu.Lock()
	if f.closed || f.maintenance.Load() || f.preparing || f.pendingSendCompletion || (f.out != nil && f.out.active()) {
		f.mu.Unlock()
		return "busy"
	}
	support := m.fileSupport(caps)
	if batchFile != nil && !support.batch {
		f.mu.Unlock()
		return "peer_unavailable"
	}
	id := randomID()
	if queued != nil {
		id = queued.ID
		if code := f.claimQueueFile(peer, id); code != "ok" {
			f.mu.Unlock()
			return code
		}
	}
	resumable := support.resume
	if resumable && !f.readyForResumableFile() {
		f.finishQueueFile(id, fileFailed, "resume_unavailable")
		f.mu.Unlock()
		return "resume_unavailable"
	}
	f.preparing = true
	f.mu.Unlock()
	var spool *os.File
	if resumable {
		var err error
		spool, err = createPrivateFile(f.history.directory, sendSpoolName(id))
		if err != nil {
			f.mu.Lock()
			f.preparing = false
			f.finishQueueFile(id, fileFailed, "resume_unavailable")
			f.mu.Unlock()
			return "resume_unavailable"
		}
	}
	file, offer, code := prepareLimitedFile(ctx, source, id, spool, queued, support.large)
	if code == "ok" && batchFile != nil && offer != *batchFile {
		code = "source_changed"
	}
	if spool != nil {
		if err := errors.Join(spool.Sync(), spool.Close()); err != nil && code == "ok" {
			code = "resume_unavailable"
		}
		if file != nil {
			_ = file.Close()
			file = nil
		}
		if code == "ok" {
			var err error
			file, err = f.history.directory.Open(sendSpoolName(id))
			if err != nil {
				code = "resume_unavailable"
			}
		}
	}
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
		code = "unavailable"
	}
	if code == "ok" {
		job := f.newJob(peer, fileWaiting, offer, false, resumable, time.Time{})
		if resumable && f.saveCheckpoint(sendCheckpointName, job, 0) != nil {
			job.timer.Stop()
			code = "resume_unavailable"
		} else {
			f.out = job
			job.file, file = file, nil
		}
	}
	if code != "ok" {
		f.finishQueueFile(id, fileFailed, code)
		if resumable {
			if file != nil {
				_ = file.Close()
				file = nil
			}
			_ = f.history.directory.Remove(sendSpoolName(id))
		}
	}
	return code
}

func prepareDeviceFile(ctx context.Context, path, id string, spool *os.File, queued *queuedFile) (*os.File, FileOffer, string) {
	return prepareLimitedFile(ctx, path, id, spool, queued, true)
}
func prepareLimitedFile(ctx context.Context, path, id string, spool *os.File, queued *queuedFile, large bool) (*os.File, FileOffer, string) {
	file, before, code := openDeviceFile(path)
	if code != "ok" {
		return nil, FileOffer{}, code
	}
	fail := func(code string) (*os.File, FileOffer, string) {
		_ = file.Close()
		return nil, FileOffer{}, code
	}
	if !large && before.Size() > LegacyFileBytes {
		return fail("file_too_large")
	}
	if spool != nil && before.Size() > LegacyFileBytes && !hasFileSpace(spool.Fd(), before.Size()) {
		return fail("disk_space")
	}
	if queued != nil && !queued.Source.matches(file, before, queued.Bytes) {
		return fail("source_changed")
	}
	hash := sha256.New()
	var output io.Writer = hash
	if spool != nil {
		output = io.MultiWriter(spool, hash)
	}
	n, err := io.Copy(output, &fileContextReader{Context: ctx, Reader: io.NewSectionReader(file, 0, before.Size())})
	after, statErr := file.Stat()
	if spool != nil && err != nil {
		return fail("resume_unavailable")
	}
	if err != nil || statErr != nil || n != before.Size() || after.Size() != before.Size() || after.ModTime() != before.ModTime() {
		return fail("invalid_file")
	}
	offer := FileOffer{ID: id, Name: filepath.Base(path), Bytes: before.Size(), SHA256: hex.EncodeToString(hash.Sum(nil))}
	if queued != nil {
		offer.Folder = queued.Folder
	}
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

// ReceivedDirectory is the folder added to a user-selected save location.
const ReceivedDirectory = receivedDirectory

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
	if f.closed || f.maintenance.Load() || !authorized() {
		return "unavailable"
	}
	if action == "CANCEL" {
		if f.out == nil || f.out.Peer != peer || f.out.ID != id ||
			(f.out.State != fileWaiting && !(f.out.resumable && f.out.active())) {
			return "stale_offer"
		}
		f.finishOutgoing(f.out, fileCanceled)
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
		if f.receiving || f.receivingChunk {
			return "busy"
		}
		if j.resumable && !f.readyForResumableFile() {
			return "resume_unavailable"
		}
		if f.hasAcceptedReceive() {
			return "busy"
		}
		dir, path, err := openReceivedDirectory(folder)
		if err != nil {
			return "unsafe_folder"
		}
		return f.acceptFileLocked(j, dir, path, authorized)
	}
	return "unavailable"
}

func (f *deviceFiles) acceptFileLocked(j *fileJob, dir *securefs.Directory, path string, authorized func() bool) string {
	if !authorized() {
		_ = dir.Close()
		return "unavailable"
	}
	if j.Bytes > LegacyFileBytes && !hasFileSpace(dir.Handle(), j.Bytes) {
		dir.Close()
		return "disk_space"
	}
	if j.resumable {
		part, err := createPrivateFile(dir, receivePartName(j.ID))
		if err == nil {
			err = errors.Join(part.Sync(), part.Close())
		}
		if err == nil {
			j.Directory = path
			err = f.saveCheckpoint(receiveCheckpointName, j, 0)
		}
		if err != nil {
			if part != nil {
				_ = dir.Remove(receivePartName(j.ID))
			}
			j.Directory = ""
			_ = dir.Close()
			return "resume_unavailable"
		}
		j.checkpoint = true
	}
	j.dir, j.Directory, j.State = dir, path, fileAccepted
	j.lastControl = time.Now()
	return "ok"
}

func (f *deviceFiles) beginFileSend(peer, id string) (io.Reader, int64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := f.out
	if f.closed || j == nil || j.Peer != peer || j.ID != id || j.resumable || j.State != fileAccepted {
		return nil, 0, false
	}
	j.State = fileSending
	return io.NewSectionReader(j.file, 0, j.Bytes), j.Bytes, true
}

func (f *deviceFiles) beginFileReceive(peer, id string) (*fileJob, *securefs.Directory) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j := f.in[peer]
	if f.closed || f.receiving || j == nil || j.ID != id || j.resumable || j.State != fileAccepted {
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
