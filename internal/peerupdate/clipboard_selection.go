package peerupdate

import (
	"os"
	"time"
)

const clipboardScopeGeneration = 634

// Used during startup or with clipboard.mu held. Only live changes need
// to invalidate pending transfers and notify observers.
func (c *clipboardState) applySelection(peer, scope string, generation int) {
	c.peer, c.scope = peer, scope
	c.imageAllowed = peer != "" && (scope == "" || scope == "images") && generation >= clipboardImageGeneration
	c.filesAllowed = peer != "" && scope == "" && generation >= clipboardFilesGeneration
}

func (c *clipboardState) allowsFormatLocked(format string) bool {
	return format == "" || c.imageAllowed && (format != "files" || c.filesAllowed)
}

func (m *Manager) SetClipboardPeer(peer string) error {
	if peer != "" && !validID(peer, 64) {
		return ErrDenied
	}
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	return m.setClipboardPeerLocked(peer)
}

func (m *Manager) EnableClipboardPeer(peer string) (bool, error) {
	if !validID(peer, 64) {
		return false, ErrDenied
	}
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	if m.clipboard.peer != "" {
		return m.clipboard.peer == peer, nil
	}
	return true, m.setClipboardPeerLocked(peer)
}

// Clear only the peer the caller observed. Another UI or CLI may have changed
// the selection since that observation; a stale off request must not clear it.
func (m *Manager) ClearClipboardPeer(expected string) (bool, error) {
	if !validID(expected, 64) {
		return false, ErrDenied
	}
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	if m.clipboard.peer == "" {
		return true, nil
	}
	if m.clipboard.peer != expected {
		return false, nil
	}
	return true, m.setClipboardPeerLocked("")
}

// EnableSessionText never upgrades persisted consent. A restart must leave
// sharing off, including when an older agent reads the same settings.
func (m *Manager) EnableSessionText(peer string) (bool, error) {
	if !validID(peer, 64) {
		return false, ErrDenied
	}
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	if m.clipboard.peer != "" {
		return m.clipboard.peer == peer && m.clipboard.scope == "session", nil
	}
	if err := m.setClipboardPeerLocked(""); err != nil {
		return false, err
	}
	m.clipboard.applySelection(peer, "session", m.generation)
	return true, nil
}

func (m *Manager) setClipboardPeerLocked(peer string) error {
	return m.setScopedClipboardLocked(peer, "")
}

func (m *Manager) EnableRestrictedClipboard(peer, scope string) (bool, error) {
	if !validID(peer, 64) || m.generation < clipboardScopeGeneration || (scope != "text" && scope != "images") {
		return false, ErrDenied
	}
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	if m.clipboard.peer != "" {
		return m.clipboard.peer == peer && m.clipboard.scope == scope, nil
	}
	err := m.setScopedClipboardLocked(peer, scope)
	return err == nil, err
}

func (m *Manager) setScopedClipboardLocked(peer, scope string) error {
	write := m.writeClipboardSetting
	if scope != "" {
		marker := restrictedMarker(peer, scope)
		if marker == peer {
			return ErrDenied
		}
		write = func(name, value string) error {
			if name == clipboardSettings[2] || (scope == "text" && name == clipboardSettings[1]) {
				value = marker
			}
			return m.writeClipboardSetting(name, value)
		}
	}
	if err := m.persistClipboardSelection(peer, write); err != nil {
		return err
	}
	m.clipboard.applySelection(peer, scope, m.generation)
	m.clipboard.localEpoch++
	m.clipboard.accessRevision++
	m.clipboard.access = ""
	m.clipboard.in = nil
	m.clipboard.out = nil
	m.clipboard.seen = nil
	m.clipboard.activeUntil = time.Time{}
	m.clipboard.clearTransferLocked()
	m.clipboardChanged()
	return nil
}

func (m *Manager) writeClipboardSetting(target, value string) error {
	name := randomID() + ".clip.tmp"
	f, err := m.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer m.root.Remove(name)
	_, err = f.WriteString(value)
	syncErr := f.Sync()
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err = m.root.Rename(name, target); err != nil {
		return err
	}
	return nil
}
