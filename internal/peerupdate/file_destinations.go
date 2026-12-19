package peerupdate

import (
	"context"
	"slices"
	"time"

	"github.com/0disoft/krasis/internal/peerupdate/filetransfer"
)

const MultiFileGeneration = 644
const MaxFileRecipients = filetransfer.MaxRecipients

type queuedDestination = filetransfer.Destination[queuedFile]
type FileDestination = filetransfer.Destination[QueuedFile]

func pendingFile(item queuedFile) bool { return item.State == fileQueued }
func (q fileQueue) nextPeer() int      { return filetransfer.NextDestination(q.Others, pendingFile) }
func (q fileQueue) busy() bool {
	return q.nextPeer() >= 0 || slices.ContainsFunc(q.Items, func(v queuedFile) bool { return pendingFile(v) || v.State == fileQueueActive })
}

func (q fileQueue) selectPeer(i int) fileQueue {
	q.Others = slices.Clone(q.Others)
	d := q.Others[i]
	q.Others[i] = queuedDestination{ID: q.ID, Peer: q.Peer, Items: q.Items}
	q.ID, q.Peer, q.Items = d.ID, d.Peer, d.Items
	return q
}

func (q fileQueue) valid() bool {
	if len(q.Others) >= MaxFileRecipients || !q.validCurrent() {
		return false
	}
	if len(q.Others) == 0 {
		return true
	}
	peers := map[string]bool{q.Peer: true}
	ids := map[string]bool{q.ID: true}
	for _, v := range q.Items {
		if v.Folder != "" || ids[v.ID] {
			return false
		}
		ids[v.ID] = true
	}
	for _, d := range q.Others {
		if peers[d.Peer] || ids[d.ID] || len(d.Items) != len(q.Items) || !(fileQueue{ID: d.ID, Peer: d.Peer, Items: d.Items}).validCurrent() {
			return false
		}
		peers[d.Peer], ids[d.ID] = true, true
		for _, v := range d.Items {
			if ids[v.ID] || v.State == fileQueueActive || v.Folder != "" {
				return false
			}
			ids[v.ID] = true
		}
	}
	return true
}

// QueueRecipients takes one native picker snapshot. Each recipient gets
// separate consent, job IDs and results, even for identical file bytes.
func (m *Manager) QueueRecipients(ctx context.Context, peers, paths []string, authorized func(string) bool) string {
	if m.generation < MultiFileGeneration || len(peers) < 2 || len(peers) > MaxFileRecipients {
		return "invalid_request"
	}
	seen := map[string]bool{}
	for _, peer := range peers {
		if seen[peer] || !validID(peer, 64) {
			return "invalid_request"
		}
		seen[peer] = true
	}
	allowed := func() bool {
		for _, peer := range peers {
			if !authorized(peer) {
				return false
			}
		}
		return true
	}
	return m.queueSelection(ctx, peers[0], "", paths, "", allowed, peers[1:]...)
}

func (v *queuedFile) checkSize(large bool) {
	if !large && v.Bytes > LegacyFileBytes {
		v.State, v.Code, v.Source, v.Bytes = fileFailed, "file_too_large", nil, 0
	}
}

func (q *fileQueue) addRecipient(peer string, large bool) {
	d := queuedDestination{ID: randomID(), Peer: peer, Items: slices.Clone(q.Items)}
	for i := range d.Items {
		v := &d.Items[i]
		v.ID = randomID()
		v.checkSize(large)
	}
	q.Others = append(q.Others, d)
}

// Called with the file lock, only after the last active job has retired.
func (f *deviceFiles) advanceDestination(q fileQueue, now time.Time) {
	i := q.nextPeer()
	if i < 0 {
		return
	}
	// Let the last receiver observe the batch completion before rotating.
	b := f.batchOut
	if b.Manifest.ID == q.ID && !terminalFileState(b.state) && !f.batchWait.Elapsed(q.ID, now, 3*time.Second) {
		return
	}
	if !f.saveFileQueue(q.selectPeer(i)) {
		f.queue.blocked = true
	}
}

func (f *deviceFiles) unavailableDestination(q fileQueue, now time.Time) {
	if !f.recipientWait.Elapsed(q.ID, now, 30*time.Second) {
		return
	}
	q.Items = slices.Clone(q.Items)
	for i := range q.Items {
		v := &q.Items[i]
		if pendingFile(*v) {
			v.State, v.Code, v.Source = fileFailed, "unavailable", nil
		}
	}
	if !f.saveFileQueue(q) {
		f.queue.blocked = true
	}
}
