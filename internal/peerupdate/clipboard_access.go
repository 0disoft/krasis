package peerupdate

import (
	"runtime"
	"time"
)

// ClipboardAccess describes the local desktop bridge. It does not grant
// consent or confirm that a particular value has been pasted.
type ClipboardAccess string

const (
	ClipboardReady              ClipboardAccess = "READY"
	ClipboardWaitingPermission  ClipboardAccess = "WAITING_PERMISSION"
	ClipboardRecovering         ClipboardAccess = "RECOVERING"
	ClipboardPermissionExpired  ClipboardAccess = "PERMISSION_EXPIRED"
	ClipboardPermissionRequired ClipboardAccess = "PERMISSION_REQUIRED"
	ClipboardUnavailable        ClipboardAccess = "UNAVAILABLE"
)

func (s ClipboardAccess) valid() bool {
	switch s {
	case ClipboardReady, ClipboardWaitingPermission, ClipboardRecovering,
		ClipboardPermissionExpired, ClipboardPermissionRequired, ClipboardUnavailable:
		return true
	}
	return false
}

// ClipboardAccessTarget identifies a selection and its current portal worker.
// Unlike the payload epoch, Revision is stable across ordinary copies.
type ClipboardAccessTarget struct {
	Peer     string
	Revision uint64
}

func (m *Manager) ClipboardAccessTarget() ClipboardAccessTarget {
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	return m.clipboard.accessTargetLocked()
}

func (c *clipboardState) accessTargetLocked() ClipboardAccessTarget {
	return ClipboardAccessTarget{Peer: c.peer, Revision: c.accessRevision}
}

func (m *Manager) SetClipboardAccess(target ClipboardAccessTarget, state ClipboardAccess) {
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	if target.Peer != "" && target == m.clipboard.accessTargetLocked() && state.valid() {
		// A replacement portal session cannot serve a selection owned by
		// the lost session. Withdraw the old paste-ready receipt.
		if m.clipboard.access == ClipboardReady && state != ClipboardReady && m.clipboard.transfer.State == "APPLIED" {
			m.clipboard.clearTransferLocked()
		}
		m.clipboard.access = state
	}
}

func (m *Manager) RetryClipboardAccess(peer string) bool {
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	if peer == "" || peer != m.clipboard.peer {
		return false
	}
	switch m.clipboard.access {
	case ClipboardPermissionExpired, ClipboardPermissionRequired:
		m.clipboard.accessRevision++
		m.clipboard.access = ClipboardRecovering
		return true
	}
	return false
}

func (c *clipboardState) observedAccessLocked(now time.Time) ClipboardAccess {
	if c.access != "" {
		return c.access
	}
	// Windows native pumps only SYNC on the ordinary desktop. Use the
	// existing short liveness window when a portal lifecycle isn't involved.
	if runtime.GOOS == "windows" && now.Before(c.activeUntil) {
		return ClipboardReady
	}
	return ""
}

func (m *Manager) clipboardAccessForPeer(peer string, now time.Time) ClipboardAccess {
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	if peer == "" || peer != m.clipboard.peer {
		return ""
	}
	return m.clipboard.observedAccessLocked(now)
}

func (m *Manager) DesktopClipboardStatus(now time.Time) (string, ClipboardAccess, ClipboardTransfer, *ClipboardTransferObservation) {
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	transfer := m.clipboardTransferLocked()
	return m.clipboard.peer, m.clipboard.observedAccessLocked(now), transfer, m.clipboard.transferObservationLocked(now)
}
