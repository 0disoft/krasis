//go:build desktop && (windows || linux)

package workspacehost

import (
	"context"
	"encoding/base64"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/clipboardshelf"
)

type RecentStatus struct {
	Enabled bool                     `json:"enabled"`
	Images  bool                     `json:"images"`
	Hours   int                      `json:"hours"`
	Items   []clipboardshelf.Summary `json:"items"`
}

type recentClipboard struct {
	settings sync.Mutex
	mu       sync.Mutex
	data     clipboardshelf.Recent
	images   bool
	hours    int
	cancel   context.CancelFunc
}

func (s *WorkspaceService) RecentClipboard(includeItems bool) RecentStatus {
	r := &s.recent
	r.mu.Lock()
	defer r.mu.Unlock()
	status := RecentStatus{Enabled: r.cancel != nil, Images: r.images, Hours: r.hours}
	if includeItems {
		status.Items = r.data.List(time.Now())
	}
	return status
}

// Every change starts a fresh consent interval. A late native read cannot
// populate a new interval, even when the settings are identical.
func (s *WorkspaceService) SetRecentClipboard(enabled, images bool, hours int) string {
	if !s.live() || s.ctx.Err() != nil || hours != 0 && hours != 1 && hours != 24 {
		return "unavailable"
	}
	r := &s.recent
	r.settings.Lock()
	defer r.settings.Unlock()
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
	}
	r.cancel, r.images, r.hours, r.data = nil, false, 0, clipboardshelf.Recent{}
	r.mu.Unlock()
	if !enabled {
		return "ok"
	}
	ctx, cancel := context.WithCancel(s.ctx)
	stream := make(chan clipboardshelf.Draft, 1)
	stop, err := s.watchRecent(ctx, images, stream)
	if err != nil {
		cancel()
		return "unavailable"
	}
	r.mu.Lock()
	r.images, r.hours, r.cancel = images, hours, cancel
	r.mu.Unlock()
	go func() {
		defer stop()
		timer := time.NewTicker(time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case d := <-stream:
				if ctx.Err() != nil || !images && len(d.PNG) != 0 {
					continue
				}
				// PNG validation decodes the entire image. Keep reads and settings
				// available until the selection is ready to publish.
				if prepared, err := clipboardshelf.PrepareRecent(d, hours); err == nil {
					r.publish(ctx, prepared)
				}
			case now := <-timer.C:
				r.mu.Lock()
				r.data.Expire(now)
				r.mu.Unlock()
			}
		}
	}()
	return "ok"
}

func (r *recentClipboard) publish(ctx context.Context, prepared clipboardshelf.PreparedRecent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ctx.Err() == nil {
		_ = r.data.RecordPrepared(prepared, time.Now())
	}
}

func (s *WorkspaceService) RecentClipboardAction(id, action string) string {
	r := &s.recent
	r.mu.Lock()
	d, err := r.data.Read(id, time.Now())
	if err != nil {
		r.mu.Unlock()
		return shelfCode(err)
	}
	switch action {
	case "copy":
		r.mu.Unlock()
		return s.writeShelfClipboard(d)
	case "save":
		if err := clipboardshelf.Add(s.base, d); err != nil {
			r.mu.Unlock()
			return shelfCode(err)
		}
	case "delete":
	default:
		r.mu.Unlock()
		return "invalid"
	}
	r.data.Remove(id)
	r.mu.Unlock()
	return "ok"
}

func (s *WorkspaceService) RecentThumbnail(id string) string {
	r := &s.recent
	r.mu.Lock()
	d, err := r.data.Read(id, time.Now())
	r.mu.Unlock()
	if err != nil || len(d.PNG) == 0 {
		return ""
	}
	data, err := clipboardshelf.DraftThumbnail(d)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(data)
}
