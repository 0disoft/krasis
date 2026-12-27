package peerupdate

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/0disoft/krasis/internal/peerupdate/filetransfer"
)

func (q fileQueue) next() int {
	return filetransfer.Next(q.Items, pendingFile)
}

func (q fileQueue) view() *FileQueueView {
	view := &FileQueueView{ID: q.ID, Peer: q.Peer, Paused: q.Paused, Unavailable: q.blocked}
	for _, item := range q.Items {
		view.Items = append(view.Items, item.QueuedFile)
	}
	for _, d := range q.Others {
		other := FileDestination{ID: d.ID, Peer: d.Peer}
		for _, item := range d.Items {
			other.Items = append(other.Items, item.QueuedFile)
		}
		view.Others = append(view.Others, other)
	}
	return view
}

func (m *Manager) QueueFiles(ctx context.Context, peer string, paths []string, authorized func() bool) string {
	return m.QueueSelection(ctx, peer, "", paths, authorized)
}
func (m *Manager) QueueSelection(ctx context.Context, peer, root string, paths []string, authorized func() bool) string {
	return m.queueSelection(ctx, peer, root, paths, "", authorized)
}

// Retry is a new explicit selection. Terminal entries never retain a path.
func (m *Manager) RetryQueuedFile(ctx context.Context, peer, id, path string, authorized func() bool) string {
	if !validID(id, 32) {
		return "stale_offer"
	}
	return m.queueSelection(ctx, peer, "", []string{path}, id, authorized)
}
func (m *Manager) queueSelection(ctx context.Context, peer, root string, paths []string, retry string, authorized func() bool, others ...string) string {
	if m.generation < FileQueueGeneration {
		return "unavailable"
	}
	if len(paths) == 0 || len(paths) > MaxQueuedFiles {
		return "queue_full"
	}
	if !validID(peer, 64) || ctx.Err() != nil || !authorized() {
		return "unavailable"
	}
	caps := m.InspectWorkspace(peer, time.Now()).Capabilities
	large := m.largeFiles(caps)
	if !large && len(paths) > LegacyQueuedFiles {
		return "queue_full"
	}
	if root != "" && !large {
		return "large_required"
	}
	if !caps.DeviceFiles {
		return "peer_unavailable"
	}
	q := fileQueue{ID: randomID(), Peer: peer, Items: make([]queuedFile, 0, len(paths))}
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		if !ValidQueuedFilePath(path) || seen[path] {
			return "invalid_file"
		}
		folder, ok := relativeFolder(root, path)
		if !ok {
			return "invalid_file"
		}
		seen[path] = true
		if ctx.Err() != nil {
			return "unavailable"
		}
		item := inspectQueueItem(path)
		item.ID, item.Folder = randomID(), folder
		item.checkSize(large || len(others) > 0)
		q.Items = append(q.Items, item)
	}
	for _, target := range others {
		c := m.InspectWorkspace(target, time.Now()).Capabilities
		if !c.DeviceFiles {
			return "peer_unavailable"
		}
		if !m.largeFiles(c) && len(paths) > LegacyQueuedFiles {
			return "queue_full"
		}
		q.addRecipient(target, m.largeFiles(c))
	}
	if !large && len(others) > 0 {
		for i := range q.Items {
			q.Items[i].checkSize(large)
		}
	}
	if !validSelectionTree(q.tree()) {
		return "invalid_file"
	}
	f := &m.files
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.maintenance.Load() || ctx.Err() != nil || !authorized() {
		return "unavailable"
	}
	if f.queue.busy() {
		return "busy"
	}
	if retry != "" {
		previous := f.queue
		if previous.Peer != peer {
			for i, d := range previous.Others {
				if d.Peer == peer {
					previous = previous.selectPeer(i)
					break
				}
			}
		}
		if previous.Peer != peer || f.out != nil && f.out.active() || f.preparing {
			return "stale_offer"
		}
		if !large && previous.extended() {
			return "large_required"
		}
		index := slices.IndexFunc(previous.Items, func(item queuedFile) bool {
			return item.ID == retry && item.retryable()
		})
		if index < 0 {
			return "stale_offer"
		}
		old, next := previous.Items[index], q.Items[0]
		if code := retrySourceCode(old, next); code != "ok" {
			return code
		}
		q.Others = previous.Others
		q.Items = slices.Clone(previous.Items)
		q.Items[index] = next
	}
	if !f.saveFileQueue(q) {
		return "queue_unavailable"
	}
	return "ok"
}

// EditFileQueue changes only local intent. Removing pending files remains
// possible if trust was revoked or the selected device is offline.
func (m *Manager) EditFileQueue(action, id string) string {
	f := &m.files
	f.mu.Lock()
	defer f.mu.Unlock()
	if m.generation < FileQueueGeneration || f.closed || f.maintenance.Load() {
		return "unavailable"
	}
	q := f.queue
	if q.blocked {
		return "queue_unavailable"
	}
	if action == "QUEUE_REMOVE" {
		for i, d := range q.Others {
			j := slices.IndexFunc(d.Items, func(v queuedFile) bool { return v.ID == id && pendingFile(v) })
			if j < 0 {
				continue
			}
			if f.preparing {
				return "busy"
			}
			q.Others = slices.Clone(q.Others)
			d.Items = slices.Clone(d.Items)
			d.Items[j].State, d.Items[j].Source = fileCanceled, nil
			q.Others[i] = d
			if !f.saveFileQueue(q) {
				return "queue_unavailable"
			}
			return "ok"
		}
	}
	if action == "QUEUE_NEXT" {
		if f.preparing {
			return "busy"
		}
		// Reorder pending slots only. Active and terminal records retain their indices.
		index := slices.IndexFunc(q.Items, func(item queuedFile) bool { return id != "" && item.ID == id && item.State == fileQueued })
		if index < 0 {
			return "stale_offer"
		}
		if index == q.next() {
			return "ok"
		}
		// The receiver checkpoints a forward-only position in the published
		// manifest. Moving a later item ahead would skip earlier files.
		if f.batchOut.Manifest.ID == q.ID {
			return "busy"
		}
		q.Items = slices.Clone(q.Items)
		item := q.Items[index]
		for i := q.next(); i <= index; i++ {
			if q.Items[i].State == fileQueued {
				q.Items[i], item = item, q.Items[i]
			}
		}
		if !f.saveFileQueue(q) {
			return "queue_unavailable"
		}
		return "ok"
	}
	plan, code := filetransfer.PlanEdit(action, id, q.ID, q.next() >= 0 || q.nextPeer() >= 0, func(id string) int {
		return slices.IndexFunc(q.Items, func(item queuedFile) bool { return item.ID == id && item.State == fileQueued })
	})
	if code != "ok" {
		return code
	}
	if plan.Remove >= 0 {
		q.Items = slices.Clone(q.Items)
		q.Items[plan.Remove].State, q.Items[plan.Remove].Source = fileCanceled, nil
	} else {
		q.Paused = plan.Pause
	}
	if !f.saveFileQueue(q) {
		return "queue_unavailable"
	}
	return "ok"
}

// Coalesce notifications without blocking a producer holding the file lock.
func (f *deviceFiles) wakeQueue() {
	select {
	case f.queueWake <- struct{}{}:
	default:
	}
}

// The caller owns the worker lifetime and joins it before closing the manager.
// A timer retries pending work after a peer reconnects or maintenance ends.
func (m *Manager) RunFileQueue(ctx context.Context, authorized func(context.Context, string) bool) {
	if m.generation < FileQueueGeneration {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-m.files.queueWake:
		}
		if ctx.Err() != nil {
			return
		}
		m.runNextQueuedFile(ctx, authorized)
	}
}

func (m *Manager) runNextQueuedFile(ctx context.Context, authorized func(context.Context, string) bool) {
	f := &m.files
	f.mu.Lock()
	if f.closed || f.maintenance.Load() || ctx.Err() != nil {
		f.mu.Unlock()
		return
	}
	// A failed retry remains visible as HistoryUnavailable until saved.
	_ = f.history.retryWrite()
	if f.pendingBatchCompletion {
		f.saveReceiveBatch(f.batchIn)
	}
	if f.preparing || !f.flushQueueWriteLocked() {
		f.mu.Unlock()
		return
	}
	if batch := f.queue.pendingBatch; batch != nil {
		f.mu.Unlock()
		if ctx.Err() != nil || !authorized(ctx, batch.Peer) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if ctx.Err() != nil || f.closed || f.maintenance.Load() || f.preparing ||
			f.out != nil && f.out.active() || f.queue.pendingBatch != batch {
			return
		}
		if f.saveSendBatch(*batch) {
			f.queue.blocked = false
		}
		return
	}
	q := f.queue
	index := q.next()
	if q.Paused || q.blocked || f.out != nil && f.out.active() || ctx.Err() != nil {
		f.mu.Unlock()
		return
	}
	if index < 0 {
		f.advanceDestination(q, time.Now())
		f.mu.Unlock()
		return
	}
	if len(q.Others) > 0 {
		f.mu.Unlock()
		allowed := authorized(ctx, q.Peer)
		f.mu.Lock()
		if ctx.Err() != nil || f.closed || f.preparing || f.maintenance.Load() || f.queue.ID != q.ID || f.queue.Paused || f.queue.blocked || f.out != nil && f.out.active() || !slices.Equal(q.Items, f.queue.Items) {
			f.mu.Unlock()
			return
		}
		q = f.queue
		caps := m.InspectWorkspace(q.Peer, time.Now()).Capabilities
		if !allowed || !caps.DeviceFiles || !m.largeFiles(caps) && q.extended() {
			f.unavailableDestination(q, time.Now())
			f.mu.Unlock()
			return
		}
		f.recipientWait = filetransfer.Wait{}
	}
	caps := m.InspectWorkspace(q.Peer, time.Now()).Capabilities
	if !m.largeFiles(caps) && q.extended() {
		f.mu.Unlock()
		return
	}
	var expected *FileOffer
	batchSupported := m.fileSupport(caps).batch
	if batchSupported && f.batchOut.Manifest.ID == q.ID {
		switch f.batchOut.state {
		case fileAccepted:
			for _, file := range f.batchOut.Manifest.Files {
				if file.ID == q.Items[index].ID {
					expected = &file
					break
				}
			}
			if expected == nil {
				f.queue.blocked = true
				f.mu.Unlock()
				return
			}
		case fileDeclined, fileExpired, fileDone:
			state := f.batchOut.state
			if state == fileDone {
				state = fileCanceled
			}
			f.rejectQueuedBatchLocked(q, state)
			f.mu.Unlock()
			return
		default:
			f.mu.Unlock()
			return
		}
	} else if batchSupported && eligibleFileBatch(q) {
		f.mu.Unlock()
		m.prepareSendBatch(ctx, q, func() bool { return authorized(ctx, q.Peer) })
		return
	}
	item := q.Items[index]
	f.mu.Unlock()
	allowed := func() bool { return authorized(ctx, q.Peer) }
	if ctx.Err() != nil || !allowed() {
		return
	}
	prepare, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	m.offerFile(prepare, q.Peer, item.Source.Path, &item, expected, allowed)
}

// Claim the first entry durably before publishing its offer. Store the same ID
// in the normal send checkpoint, so a restart cannot create a second offer.
func (f *deviceFiles) claimQueueFile(peer, id string) string {
	q := f.queue
	index := q.next()
	if q.blocked {
		return "queue_unavailable"
	}
	if q.Paused || index < 0 || q.Peer != peer || q.Items[index].ID != id {
		return "stale_offer"
	}
	q.Items = slices.Clone(q.Items)
	q.Items[index].State, q.Items[index].Source = fileQueueActive, nil
	if !f.saveFileQueue(q) {
		// No offer exists yet. Recover the queued source, never an orphan ACTIVE record.
		f.queue.blocked, f.queue.pendingWrite = true, true
		return "queue_unavailable"
	}
	return "ok"
}

func (f *deviceFiles) finishQueueFile(id, state, code string) bool {
	q := f.queue
	index := slices.IndexFunc(q.Items, func(item queuedFile) bool { return item.ID == id && item.State == fileQueueActive })
	if index < 0 {
		return true
	}
	q.Items = slices.Clone(q.Items)
	q.Items[index].State, q.Items[index].Code = state, code
	return f.saveWorkerProgress(q)
}

// Only retry the local queue snapshot. User edits and file offers are not replayed.
func (f *deviceFiles) saveWorkerProgress(q fileQueue) bool {
	if f.saveFileQueue(q) {
		return true
	}
	q.blocked, q.pendingWrite = true, true
	f.queue = q
	return false
}

func (f *deviceFiles) flushQueueWriteLocked() bool {
	if !f.queue.pendingWrite {
		return true
	}
	q := f.queue
	q.blocked, q.pendingWrite = false, false
	if !f.writeFileQueue(q) {
		return false
	}
	if f.pendingSendCompletion {
		f.pendingSendCompletion = false
		f.clearSendCheckpoint(f.out.ID)
	}
	return true
}

func (item queuedFile) retryable() bool {
	return item.Folder == "" && (item.State == fileFailed || item.State == fileExpired)
}

func retrySourceCode(old, next queuedFile) string {
	if next.Code != "" {
		return next.Code
	}
	// Only initial inspection failures can leave the size unknown.
	// Older queues use the same codes for some later failures.
	unknownSize := old.Bytes == 0 && (old.Code == "invalid_file" || old.Code == "file_too_large")
	if old.Name != next.Name || !unknownSize && old.Bytes != next.Bytes {
		return "source_changed"
	}
	return "ok"
}

func inspectQueueItem(path string) queuedFile {
	source, size, code := inspectQueuedSource(path)
	item := queuedFile{QueuedFile: QueuedFile{Name: filepath.Base(path), Bytes: size, State: fileQueued}, Source: source}
	if code != "ok" {
		item.State, item.Code = fileFailed, code
	}
	return item
}
