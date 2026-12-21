//go:build workspace_preview && (linux || windows)

package peerupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"time"
)

// WorkspaceCopy names one immutable desktop selection. The caller exchanges
// only the descriptor, never a shelf path, restore token or selection buffer.
type WorkspaceCopy struct {
	ID, Format, SHA256 string
	Size               int64
}

func (m *Manager) WorkspaceCopy(peer string) (WorkspaceCopy, io.ReaderAt, error) {
	ok, id, size, format, _ := m.ClipboardPayloadInfo(peer)
	if !ok || id == "" || format == "files" || m.WorkspaceDataScope == nil {
		return WorkspaceCopy{}, nil, ErrDenied
	}
	v := m.clipboardOutgoing(peer, id)
	if v == nil || v.Format != format {
		return WorkspaceCopy{}, nil, ErrDenied
	}
	var src io.ReaderAt
	if format == "" {
		format = "text"
		src = strings.NewReader(v.Text)
	} else {
		src, ok = v.body.(io.ReaderAt)
		if !ok {
			return WorkspaceCopy{}, nil, ErrDenied
		}
	}
	h := sha256.New()
	if _, e := io.CopyN(h, io.NewSectionReader(src, 0, int64(size)), int64(size)); e != nil {
		return WorkspaceCopy{}, nil, e
	}
	return WorkspaceCopy{id, format, hex.EncodeToString(h.Sum(nil)), int64(size)}, src, nil
}

// Capture the receiving desktop's selection epoch before any data arrives.
// A newer local copy wins even when the paired target remains unchanged.
func (m *Manager) BindWorkspaceCopy(peer string, copy WorkspaceCopy, sending bool) (func() bool, func(context.Context, io.Reader) error, error) {
	format := copy.Format
	if format == "text" {
		format = ""
	} else if format != "png" && format != "dib" {
		return nil, nil, ErrDenied
	}
	scope := m.dataScope(peer, format, sending)
	if scope == "" || scope == "legacy" || !validID(copy.ID, 32) || !validID(copy.SHA256, 64) || copy.Size < 0 || copy.Size > int64(clipboardPayloadLimit(format)) {
		return nil, nil, ErrDenied
	}
	c := &m.clipboard
	c.mu.Lock()
	epoch := c.localEpoch
	c.mu.Unlock()
	current := func() bool {
		if m.dataScope(peer, format, sending) != scope {
			return false
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.peer == peer && c.localEpoch == epoch && c.allowsFormatLocked(format) && time.Now().Before(c.activeUntil) && (!sending || c.out != nil && c.out.ID == copy.ID && time.Now().Before(c.out.expires))
	}
	if !current() {
		return nil, nil, ErrDenied
	}
	finish := func(ctx context.Context, r io.Reader) error {
		if sending {
			m.clipboardSent(peer, copy.ID)
			return nil
		}
		return m.receiveClipboardPayload(peer, copy.ID, format, r, current, false, clipboardReceiveOptions{signal: ctx})
	}
	return current, finish, nil
}
