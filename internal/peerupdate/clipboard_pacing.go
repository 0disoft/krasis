package peerupdate

import (
	"context"
	"io"
	"time"
)

const clipboardSlice = 128 << 10

// Pace by bytes, not Read calls. HTTP may fragment the same body into
// thousands of short reads. Keep one publication, one deadline and one ACK.
type clipboardStream struct {
	ctx       context.Context
	source    io.Reader
	busy      func() bool
	remaining int
	timer     *time.Timer
}

// PacedClipboardReader caps large reads and rechecks live pressure between slices.
func (m *Manager) PacedClipboardReader(ctx context.Context, src io.Reader, size int) io.Reader {
	if size <= clipboardSlice {
		return src
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return &clipboardStream{ctx: ctx, source: src, busy: m.yieldFiles, remaining: clipboardSlice}
}

func (s *clipboardStream) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) == 0 {
		return 0, nil
	}
	if s.remaining == 0 {
		if s.busy() {
			const pause = 2 * time.Millisecond
			if s.timer == nil {
				s.timer = time.NewTimer(pause)
			} else {
				s.timer.Reset(pause)
			}
			select {
			case <-s.ctx.Done():
				s.timer.Stop()
				return 0, s.ctx.Err()
			case <-s.timer.C:
			}
		}
		s.remaining = clipboardSlice
	}
	n, err := s.source.Read(p[:min(len(p), s.remaining)])
	s.remaining -= n
	return n, err
}
