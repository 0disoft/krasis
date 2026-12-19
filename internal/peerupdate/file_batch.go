package peerupdate

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/0disoft/krasis/internal/securefs"
)

const (
	FileBatchGeneration = 611
	fileBatchLifetime   = 15 * time.Minute
)

type fileManifest struct {
	ID    string      `json:"id"`
	Files []FileOffer `json:"files"`
}

// A folder needs batch consent even when only one file survives preparation.
func requiresBatchReview(count int, folder string) bool {
	return count > 1 || count == 1 && folder != ""
}

func (m fileManifest) requiresReview() bool {
	return len(m.Files) != 0 && requiresBatchReview(len(m.Files), m.Files[0].Folder)
}

func (m fileManifest) valid() bool {
	if !validID(m.ID, 32) || !m.requiresReview() || len(m.Files) > MaxQueuedFiles {
		return false
	}
	seen := make(map[string]bool, len(m.Files))
	for _, file := range m.Files {
		if !file.valid() || seen[file.ID] {
			return false
		}
		seen[file.ID] = true
	}
	return validTree(m.Files)
}

func (m fileManifest) equal(other fileManifest) bool {
	return m.ID == other.ID && slices.Equal(m.Files, other.Files)
}

type fileBatchOffer struct {
	fileManifest
	Complete bool `json:"complete,omitempty"`
}

type fileBatchReceipt struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

type IncomingFileBatch struct {
	ID        string      `json:"id"`
	Peer      string      `json:"peer"`
	State     string      `json:"state"`
	Directory string      `json:"directory,omitempty"`
	Files     []FileOffer `json:"files"`
	Bytes     int64       `json:"bytes"`
}

type sendFileBatch struct {
	Manifest fileManifest `json:"manifest"`
	Peer     string       `json:"peer"`
	state    string
}

type receiveFileBatch struct {
	Root      string       `json:"root,omitempty"`
	ReviewID  string       `json:"reviewId"`
	Manifest  fileManifest `json:"manifest"`
	Peer      string       `json:"peer"`
	State     string       `json:"state"`
	Until     time.Time    `json:"until"`
	Directory string       `json:"directory,omitempty"`
	Started   int          `json:"started,omitempty"`
}

func (b receiveFileBatch) state(now time.Time) string {
	if (b.State == fileWaiting || b.State == fileAccepted) && !now.Before(b.Until) {
		return fileExpired
	}
	return b.State
}

func (b receiveFileBatch) view(now time.Time) *IncomingFileBatch {
	state := b.state(now)
	if state != fileWaiting && state != fileAccepted {
		return nil
	}
	view := &IncomingFileBatch{ID: b.ReviewID, Peer: b.Peer, State: state, Directory: b.Directory, Files: slices.Clone(b.Manifest.Files)}
	if b.Root != "" {
		view.Directory = filepath.Join(b.Directory, b.Root)
	}
	for _, file := range view.Files {
		view.Bytes += file.Bytes
	}
	return view
}

func (m *Manager) DecideFileBatch(peer, id, action, folder string, authorized func() bool) string {
	f := &m.files
	f.mu.Lock()
	defer f.mu.Unlock()
	if m.generation < FileBatchGeneration || f.closed || f.maintenance.Load() || !authorized() {
		return "unavailable"
	}
	b := f.batchIn
	if b.Peer != peer || b.ReviewID != id || b.state(time.Now()) != fileWaiting {
		return "stale_offer"
	}
	var created *securefs.Directory
	switch action {
	case "BATCH_ACCEPT", "BATCH_COPY":
		dir, path, err := openReceivedDirectory(folder)
		if err != nil {
			return "unsafe_folder"
		}
		defer dir.Close()
		if !authorized() {
			return "unavailable"
		}
		var code string
		created, code = b.prepareDestination(dir, action == "BATCH_COPY")
		if code != "ok" {
			return code
		}
		if created != nil {
			defer created.Close()
		}
		b.Directory, b.State = path, fileAccepted
		if b.Manifest.extended() {
			b.Until = time.Now().Add(24 * time.Hour)
		}
	case "BATCH_DECLINE":
		b.State = fileDeclined
	default:
		return "invalid_request"
	}
	if !f.saveReceiveBatch(b) {
		// Only roll back the empty directory created for this review.
		if created != nil {
			_ = created.RemoveSelf()
		}
		return "resume_unavailable"
	}
	return "ok"
}

func (f *deviceFiles) observeBatchLocked(peer string, frame fileFrame) {
	now := time.Now()
	if r := frame.BatchReceipt; r != nil && f.batchOut.Peer == peer && f.batchOut.Manifest.ID == r.ID {
		// A delayed reply cannot undo acceptance or a terminal decision.
		switch f.batchOut.state {
		case fileDone, fileDeclined, fileExpired:
		default:
			if r.State != fileWaiting || f.batchOut.state == "" {
				if f.batchOut.state != r.State {
					f.wakeQueue()
				}
				f.batchOut.state = r.State
			}
		}
	}
	offer := frame.Batch
	if offer == nil {
		return
	}
	b := f.batchIn
	if b.Peer == peer && b.Manifest.ID == offer.ID {
		if b.Manifest.equal(offer.fileManifest) && offer.Complete && (b.state(now) == fileWaiting || b.state(now) == fileAccepted) &&
			(f.in[peer] == nil || !f.in[peer].acceptedReceive()) {
			b.State = fileDone
			if !f.saveReceiveBatch(b) {
				// The sender may rotate away before the next poll. Retire the
				// review locally but withhold its receipt until the write succeeds.
				f.batchIn = b
				f.pendingBatchCompletion = true
			}
		}
		return
	}
	if offer.Complete || f.in[b.Peer] != nil && f.in[b.Peer].acceptedReceive() {
		return
	}
	// A sender can submit its next queue before its previous completion
	// notification arrives. Require a fresh review for the new manifest.
	if b.Peer != peer && (b.state(now) == fileWaiting || b.state(now) == fileAccepted) {
		return
	}
	f.saveReceiveBatch(receiveFileBatch{ReviewID: randomID(), Manifest: offer.fileManifest, Peer: peer, State: fileWaiting, Until: now.Add(fileBatchLifetime)})
}

func (f *deviceFiles) batchFrameLocked(peer string, frame *fileFrame, incomingID string) {
	b := f.batchOut
	if b.Peer == peer && b.Manifest.ID == f.queue.ID {
		active := slices.ContainsFunc(f.queue.Items, func(item queuedFile) bool {
			return item.State == fileQueued || item.State == fileQueueActive
		})
		frame.Batch = &fileBatchOffer{fileManifest: b.Manifest, Complete: !active}
		if frame.Offer != nil && slices.Contains(b.Manifest.Files, *frame.Offer) {
			frame.BatchFile = b.Manifest.ID
		}
	}
	r := f.batchIn
	if !f.pendingBatchCompletion && r.Peer == peer && (incomingID == "" || r.Manifest.ID == incomingID) {
		frame.BatchReceipt = &fileBatchReceipt{ID: r.Manifest.ID, State: r.state(time.Now())}
	}
}

// The manifest alone never accepts a file. Commit its exact position before
// returning an ACCEPTED receipt, then use the existing per-file checkpoint.
func (f *deviceFiles) acceptBatchFileLocked(peer, batchID string, offer FileOffer, authorized func() bool) {
	b := f.batchIn
	if b.Peer != peer || b.Manifest.ID != batchID {
		return
	}
	index := slices.Index(b.Manifest.Files, offer)
	if index < 0 {
		return
	}
	j := f.in[peer]
	if j != nil && j.resumable && j.offer == offer && j.acceptedReceive() {
		// A restart between writing the file checkpoint and advancing the
		// batch position can only restore this exact file.
		if index >= b.Started {
			b.Started = index + 1
			if !f.saveReceiveBatch(b) {
				f.finishIncoming(j, fileFailed)
				return
			}
		}
		j.observeFileControl(time.Now())
		return
	}
	f.prune()
	if f.rememberFileReceiptLocked(peer, offer) || b.state(time.Now()) != fileAccepted {
		return
	}
	if index < b.Started || f.receiving || f.receivingChunk || !authorized() {
		return
	}
	j = f.in[peer]
	if j != nil && j.resumable && j.acceptedReceive() {
		// The sender may advance without an empty control frame after canceling.
		if previous := slices.Index(b.Manifest.Files, j.offer); previous >= 0 && previous < index {
			f.finishIncoming(j, fileCanceled)
		}
	}
	if f.hasAcceptedReceive() || (j != nil && j.active()) || (j == nil && len(f.in) >= maxIncomingFileOffers) {
		return
	}
	if !f.readyForResumableFile() {
		return
	}
	dir, err := b.openDestination(offer)
	j = f.newJob(peer, fileWaiting, offer, true, true, time.Time{})
	if err != nil || f.acceptFileLocked(j, dir, b.destination(offer), authorized) != "ok" {
		if !authorized() {
			j.release()
			return
		}
		// Report a terminal result for this item so a broken destination cannot
		// hold all the other approved items until expiry.
		f.setIncoming(peer, j)
		f.finishIncoming(j, fileFailed)
		return
	}
	b.Started = index + 1
	if !f.saveReceiveBatch(b) {
		f.finishIncoming(j, fileFailed)
		return
	}
	f.setIncoming(peer, j)
}

// Capture hashes sequentially without creating any send spools. The existing
// source identity checks and a comparison against this manifest are repeated
// when each file is eventually prepared.
func (m *Manager) prepareSendBatch(ctx context.Context, q fileQueue, authorized func() bool) {
	f := &m.files
	f.mu.Lock()
	if f.closed || f.preparing || f.maintenance.Load() || f.queue.ID != q.ID || f.queue.blocked ||
		f.queue.Paused || !slices.Equal(f.queue.Items, q.Items) || f.batchOut.Manifest.ID == q.ID ||
		f.out != nil && f.out.active() {
		f.mu.Unlock()
		return
	}
	f.preparing = true
	f.mu.Unlock()
	manifest := fileManifest{ID: q.ID}
	updated := slices.Clone(q.Items)
	prepare, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	complete := true
	for i, item := range q.Items {
		if prepare.Err() != nil || !authorized() {
			complete = false
			break
		}
		if item.State != fileQueued {
			continue
		}
		file, offer, code := prepareDeviceFile(prepare, item.Source.Path, item.ID, nil, &item)
		if file != nil {
			_ = file.Close()
		}
		if code == "ok" {
			manifest.Files = append(manifest.Files, offer)
		} else {
			updated[i].State, updated[i].Code, updated[i].Source = fileFailed, "source_changed", nil
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.preparing = false
	if !complete || prepare.Err() != nil || !authorized() || f.closed || f.queue.ID != q.ID || f.queue.Paused ||
		!slices.Equal(f.queue.Items, q.Items) {
		return
	}
	if !slices.Equal(updated, q.Items) {
		// A pending file for another recipient may have been removed before preparation.
		q.Others = f.queue.Others
		q.Items = updated
		if !f.saveWorkerProgress(q) {
			return
		}
	}
	if manifest.requiresReview() && !f.saveSendBatch(sendFileBatch{Manifest: manifest, Peer: q.Peer}) {
		f.queue.blocked = true
	}
}

func eligibleFileBatch(q fileQueue) bool {
	count := 0
	var folder string
	for _, item := range q.Items {
		switch item.State {
		case fileQueued:
			count++
			folder = item.Folder
		case fileFailed, fileCanceled:
		default:
			return false
		}
	}
	return requiresBatchReview(count, folder)
}

func (f *deviceFiles) rejectQueuedBatchLocked(q fileQueue, state string) {
	q.Items = slices.Clone(q.Items)
	for i := range q.Items {
		if q.Items[i].State == fileQueued {
			q.Items[i].State, q.Items[i].Source = state, nil
		}
	}
	f.saveWorkerProgress(q)
}

func (b receiveFileBatch) valid() bool {
	if !validID(b.ReviewID, 32) || !validID(b.Peer, 64) || !b.Manifest.valid() || b.Until.IsZero() ||
		b.Until.After(time.Now().Add(24*time.Hour)) || b.Started < 0 || b.Started > len(b.Manifest.Files) {
		return false
	}
	switch b.State {
	case fileWaiting, fileDeclined:
		return b.Directory == "" && b.Started == 0
	case fileDone:
		if b.Directory == "" {
			return b.Started == 0
		}
		fallthrough
	case fileAccepted:
		return ((b.Manifest.Files[0].Folder == "" && b.Root == "") || (b.Manifest.Files[0].Folder != "" && validDeviceFileName(b.Root))) && filepath.IsAbs(b.Directory) && len(b.Directory) <= 8192 && filepath.Base(b.Directory) == receivedDirectory
	default:
		return false
	}
}
