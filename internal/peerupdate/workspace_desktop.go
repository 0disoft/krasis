package peerupdate

import "time"

// DataAuthorization retains the local workspace decision across asynchronous
// checks. The management connection still verifies the paired certificate.
func (m *Manager) DataAuthorization(peer, format string, sending bool, trusted func() bool) func() bool {
	scope := m.WorkspaceDataScope
	if scope == nil {
		return trusted
	}
	initial := scope(peer, format, sending)
	return func() bool { return initial != "" && trusted() && scope(peer, format, sending) == initial }
}

// RecordWorkspaceReceipt accepts only the durable result of Publish, including
// a verified recovery after a lost acknowledgement. Never trust a UI path.
func (m *Manager) RecordWorkspaceReceipt(j *WorkspaceJob) error {
	if j == nil || !j.incoming || !j.record.Published {
		return ErrDenied
	}
	f := j.record.File
	item := FileTransferJob{ID: f.Offer.ID, Peer: f.Peer, Name: f.Offer.Name, Bytes: f.Offer.Bytes, State: fileDone, Directory: f.Directory}
	if !ReceivedPath(item.Directory) {
		return ErrDenied
	}
	m.files.mu.Lock()
	defer m.files.mu.Unlock()
	h := &m.files.history
	if m.files.closed || h.blocked || h.directory == nil {
		return ErrDenied
	}
	for _, old := range h.items {
		if old.Peer == item.Peer && old.ID == item.ID && old.State == fileDone && (old.Directory != item.Directory || old.Name != item.Name || old.Bytes != item.Bytes) {
			return ErrDenied
		}
	}
	h.record(item)
	if h.unsaved {
		return ErrDenied
	}
	return nil
}

func (m *Manager) dataScope(peer, format string, sending bool) string {
	if m.WorkspaceDataScope == nil {
		return "legacy"
	}
	return m.WorkspaceDataScope(peer, format, sending)
}

// The desktop file protocol carries offers and receipts together. A switch
// cannot strand a pending decision or reinterpret a queued legacy transfer.
func (m *Manager) WorkspaceDataIdle() bool {
	m.files.mu.Lock()
	defer m.files.mu.Unlock()
	f := &m.files
	if f.closed || f.maintenance.Load() || f.activeWork() || f.queue.busy() || f.batchIn.view(time.Now()) != nil {
		return false
	}
	for _, j := range f.in {
		if j != nil && j.active() {
			return false
		}
	}
	return true
}
