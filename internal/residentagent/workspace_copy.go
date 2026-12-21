//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"bytes"
	"context"
	"io"
	"net"

	"github.com/0disoft/krasis/internal/peerupdate"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// RunWorkspaceCopy uses the same pending copy and receipt as desktop SYNC.
// Admission is serial by default. No automatic consent or shelf recording.
func (o *Operations) RunWorkspaceCopy(ctx context.Context, raw net.Conn, r PairRun, copy peerupdate.WorkspaceCopy) error {
	if raw == nil {
		return v1.ErrInvalid
	}
	if o.updates == nil || r.Transfer != nil || r.Actions != nil || r.Port != nil || r.Recovery != nil || r.selection {
		raw.Close()
		return v1.ErrDenied
	}
	current, finish, e := o.updates.BindWorkspaceCopy(r.Review.Peer, copy, r.Sending)
	if e != nil {
		raw.Close()
		return e
	}
	t := &PairTransfer{ID: copy.ID, Format: copy.Format, SHA256: copy.SHA256, Size: copy.Size, current: current}
	if r.Sending {
		descriptor, source, err := o.updates.WorkspaceCopy(r.Review.Peer)
		if err != nil || descriptor != copy {
			raw.Close()
			return v1.ErrStale
		}
		t.Source = source
	} else {
		stage := copyStage(make([]byte, copy.Size))
		t.Staging = stage
		t.Publish = func(ctx context.Context) error { return finish(ctx, bytes.NewReader(stage)) }
	}
	r.Transfer = t
	if e = o.RunWorkspacePair(ctx, raw, r); e != nil {
		return e
	}
	if r.Sending {
		return finish(ctx, nil)
	}
	return nil
}

// Clipboard data stays in bounded memory until the receiver verifies it.
type copyStage []byte

func (s copyStage) Sync() error { return nil }
func (s copyStage) Truncate(n int64) error {
	if int64(len(s)) != n {
		return v1.ErrInvalid
	}
	return nil
}
func (s copyStage) ReadAt(p []byte, off int64) (int, error) { return bytes.NewReader(s).ReadAt(p, off) }
func (s copyStage) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 || off > int64(len(s)-len(p)) {
		return 0, io.ErrShortWrite
	}
	return copy(s[off:], p), nil
}

func (o *Operations) WorkspaceCopy(peer string) (peerupdate.WorkspaceCopy, error) {
	if o.updates == nil {
		return peerupdate.WorkspaceCopy{}, v1.ErrDenied
	}
	offer, _, err := o.updates.WorkspaceCopy(peer)
	return offer, err
}
