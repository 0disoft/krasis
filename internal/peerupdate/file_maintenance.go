package peerupdate

// Called while the resident agent holds its lifecycle mutex. File handlers
// may hold their own mutex while checking authorization against that agent;
// a contended file lock must defer maintenance, never wait for the handler.
func (m *Manager) FilesReadyForMaintenance() bool {
	f := &m.files
	if !f.mu.TryLock() {
		return false
	}
	defer f.mu.Unlock()
	return !f.closed && !f.maintenance.Load() && !f.activeWork()
}

func (m *Manager) HoldFilesForMaintenance() bool {
	f := &m.files
	if !f.mu.TryLock() {
		return false
	}
	defer f.mu.Unlock()
	if f.closed || f.maintenance.Load() || f.activeWork() {
		return false
	}
	f.maintenance.Store(true)
	return true
}

func (m *Manager) ReleaseFilesForMaintenance() {
	m.files.maintenance.Store(false)
	m.files.wakeQueue()
}

func (f *deviceFiles) activeWork() bool {
	// An unsolicited offer cannot delay this PC's updates.
	return f.preparing || f.receiving || f.sendingChunk || f.receivingChunk ||
		f.out != nil && f.out.active() || f.hasAcceptedReceive()
}
