package peerupdate

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	"github.com/0disoft/krasis/internal/peerupdate/filetransfer"
)

func (q fileQueue) next() int {
	return slices.IndexFunc(q.Items, func(item queuedFile) bool { return item.State == fileQueued })
}

func (q fileQueue) view() *FileQueueView {
	view := &FileQueueView{ID: q.ID, Peer: q.Peer, Paused: q.Paused, Unavailable: q.blocked}
	for _, item := range q.Items {
		view.Items = append(view.Items, item.QueuedFile)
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
func (m *Manager) queueSelection(ctx context.Context, peer, root string, paths []string, retry string, authorized func() bool) string {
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
		source, size, code := inspectQueuedSource(path)
		if size > LegacyFileBytes && !large {
			source, size, code = nil, 0, "file_too_large"
		}
		item := queuedFile{QueuedFile: QueuedFile{Folder: folder, ID: randomID(), Name: filepath.Base(path), Bytes: size, State: fileQueued}, Source: source}
		if code != "ok" {
			item.State, item.Code = fileFailed, code
		}
		q.Items = append(q.Items, item)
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
	if slices.ContainsFunc(f.queue.Items, func(item queuedFile) bool { return item.State == fileQueued || item.State == fileQueueActive }) {
		return "busy"
	}
	if retry != "" {
		if f.queue.Peer != peer || f.out != nil && f.out.active() || f.preparing {
			return "stale_offer"
		}
		if !large && f.queue.extended() {
			return "large_required"
		}
		index := slices.IndexFunc(f.queue.Items, func(item queuedFile) bool {
			return item.ID == retry && item.Folder == "" && (item.State == fileFailed || item.State == fileExpired)
		})
		if index < 0 {
			return "stale_offer"
		}
		old, next := f.queue.Items[index], q.Items[0]
		if next.Code != "" {
			return next.Code
		}
		// Only initial inspection failures can leave the size unknown.
		// Older queues use the same codes for some later failures.
		unknownSize := old.Bytes == 0 && (old.Code == "invalid_file" || old.Code == "file_too_large")
		if old.Name != next.Name || !unknownSize && old.Bytes != next.Bytes {
			return "source_changed"
		}
		q.Items = slices.Clone(f.queue.Items)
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
	plan, code := filetransfer.PlanEdit(action, id, q.ID, q.next() >= 0, func(id string) int {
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
	if f.closed || f.maintenance.Load() || f.preparing || !f.flushSendCompletionLocked() {
		f.mu.Unlock()
		return
	}
	q := f.queue
	index := q.next()
	if index < 0 || q.Paused || q.blocked || f.out != nil && f.out.active() {
		f.mu.Unlock()
		return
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
		f.queue.blocked = true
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
	if f.saveFileQueue(q) {
		return true
	}
	// Retain the observed result without advancing past the durable queue.
	q.blocked = true
	f.queue = q
	return false
}

func (f *deviceFiles) flushSendCompletionLocked() bool {
	if !f.pendingSendCompletion {
		return true
	}
	q := f.queue
	q.blocked = false
	if !f.writeFileQueue(q) {
		return false
	}
	f.pendingSendCompletion = false
	f.clearSendCheckpoint(f.out.ID)
	return true
}
