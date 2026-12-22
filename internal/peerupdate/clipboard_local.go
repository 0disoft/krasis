package peerupdate

import (
	"bytes"
	"context"
	"time"
)

// Caller holds m.mu and clipboard.mu, in that order.
func (m *Manager) noteClipboardLocalChangeLocked(peer string) {
	if remoteID := m.peers[peer].info.ClipboardID; remoteID != "" {
		m.clipboard.seen = append(m.clipboard.seen, remoteID)
		if len(m.clipboard.seen) > 64 {
			m.clipboard.seen = m.clipboard.seen[1:]
		}
	}
	m.clipboard.localEpoch++
	m.clipboard.out, m.clipboard.in = nil, nil
	if m.clipboard.transfer.State == "APPLIED" || m.clipboard.transfer.State == "READY" || m.clipboard.transfer.State == "SENT" {
		m.clipboard.clearTransferLocked()
	}
	m.clipboardChanged()
}

func (m *Manager) reserveClipboardLocal(peer, format string) (uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	if peer == "" || m.clipboard.peer != peer {
		return 0, ErrDenied
	}
	m.clipboard.activeUntil = time.Now().Add(clipboardActivityTTL)
	m.noteClipboardLocalChangeLocked(peer)
	if !m.clipboard.allowsFormatLocked(format) {
		return 0, ErrDenied
	}
	return m.clipboard.localEpoch, nil
}

// Reserve order before expensive preparation, then publish only if the same
// selection and local copy still own the slot. No payload work holds m.mu or
// clipboard.mu. The callback permits deterministic tests of concurrent changes.
func (m *Manager) queueClipboardLocal(ctx context.Context, peer string, local *ClipboardValue, prepare func(*ClipboardValue) (*ClipboardValue, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	scope := m.dataScope(peer, local.Format, true)
	epoch, err := m.reserveClipboardLocal(peer, local.Format)
	if err != nil {
		return err
	}
	if scope == "" {
		return ErrDenied
	}
	if local.Format != "" {
		// Keep at most one large copy/validation in flight. Text and selection
		// changes remain responsive and can invalidate a waiting media copy.
		if err := m.clipboard.prepareMu.LockContext(ctx); err != nil {
			return err
		}
		defer m.clipboard.prepareMu.Unlock()
		m.clipboard.mu.Lock()
		current := m.clipboard.peer == peer && m.clipboard.localEpoch == epoch
		m.clipboard.mu.Unlock()
		if !current {
			return ErrDenied
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	value, err := prepare(local)
	if err != nil {
		return err
	}
	m.clipboard.mu.Lock()
	defer m.clipboard.mu.Unlock()
	// Bounded preparation may finish after cancellation; only a live caller may
	// publish. Check under the same lock that commits selection/epoch ownership.
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.clipboard.peer != peer || m.clipboard.localEpoch != epoch ||
		!m.clipboard.allowsFormatLocked(value.Format) {
		return ErrDenied
	}
	lifetime := 15 * time.Second
	if value.Format == "files" {
		lifetime = 75 * time.Second
	}
	if m.WorkspaceDataScope != nil {
		if scope != m.dataScope(peer, value.Format, true) {
			return ErrDenied
		}
		value.workspace = scope
	}
	value.expires = time.Now().Add(lifetime)
	m.clipboard.activeUntil = time.Now().Add(clipboardActivityTTL)
	m.clipboard.out, m.clipboard.in = value, nil
	m.clipboard.setTransferLocked(value.ID, ClipboardTransfer{State: "QUEUED", Format: value.Format, Direction: "SEND", Total: int64(len(value.Data) + len(value.Text))})
	m.clipboardChanged()
	return nil
}

// QueueOwnedClipboardImage takes exclusive ownership of an image buffer, even
// on error. The caller must stop using its slice when calling this method. All
// other local entry points take a defensive copy of borrowed payloads.
func (m *Manager) QueueOwnedClipboardImage(ctx context.Context, peer, format string, data []byte) error {
	if ctx == nil || (format != "png" && format != "dib") {
		return ErrDenied
	}
	return m.queueClipboardLocal(ctx, peer, &ClipboardValue{Format: format, Data: data}, func(local *ClipboardValue) (*ClipboardValue, error) {
		return prepareClipboardValue(local, false)
	})
}

func prepareClipboardLocal(local *ClipboardValue) (*ClipboardValue, error) {
	return prepareClipboardValue(local, true)
}

func prepareClipboardValue(local *ClipboardValue, cloneData bool) (*ClipboardValue, error) {
	if local.Format == "" {
		if len(local.Data) != 0 || !validClipboardText(local.Text) {
			return nil, ErrDenied
		}
	} else if local.Text != "" || len(local.Data) == 0 || len(local.Data) > clipboardPayloadLimit(local.Format) {
		return nil, ErrDenied
	}
	value := &ClipboardValue{ID: randomID(), Text: local.Text, Format: local.Format, Data: local.Data}
	if cloneData {
		value.Data = bytes.Clone(value.Data)
	}
	if value.Format == "files" {
		valid, expanded := validateClipboardFileMetadata(value.Data)
		if !valid {
			return nil, ErrDenied
		}
		value.legacyFiles = len(value.Data) <= legacyMaxClipboardFileBytes && expanded <= legacyMaxClipboardFileBytes
	} else if value.Format != "" && !ValidClipboardPayload(value.Format, value.Data) {
		return nil, ErrDenied
	}
	return value, nil
}
