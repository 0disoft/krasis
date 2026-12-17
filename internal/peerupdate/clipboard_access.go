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
	peer, access, transfer, observation, _ := m.DesktopClipboardPolicy(now)
	return peer, access, transfer, observation
}

// Snapshot the selection and its format grant together. A concurrent revoke
// must not pair an old peer identity with the new peer's policy.
func (m *Manager) DesktopClipboardPolicy(now time.Time) (string, ClipboardAccess, ClipboardTransfer, *ClipboardTransferObservation, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	transfer := m.clipboardTransferLocked()
	remote := m.peers[m.clipboard.peer]
	projected := m.clipboard.projectReceipt(transfer, remote, now)
	observation := m.clipboard.transferObservationLocked(now)
	// Start the notice lifetime at the first receipt of this phase. Repeated
	// heartbeats must not extend it or hide a slow remote installation.
	if projected.State != transfer.State && observation != nil && remote.receiptAt.After(m.clipboard.transferStep) && !remote.receiptAt.After(now) {
		observation.ElapsedMillis = remote.receiptAt.Sub(m.clipboard.transferAt).Milliseconds()
		observation.StateAgeMillis = now.Sub(remote.receiptAt).Milliseconds()
	}
	return m.clipboard.peer, m.clipboard.observedAccessLocked(now), projected, observation, m.clipboard.scope
}
