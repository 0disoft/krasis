//go:build desktop

package workspacehost

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/0disoft/krasis/internal/launcherui"
)

func (s *WorkspaceService) watchRecent(ctx context.Context, images bool, stream chan<- clipboardshelf.Draft) (func(), error) {
	last := launcherui.RecentSequence()
	go func() {
		ticker := time.NewTicker(350 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				seq := launcherui.RecentSequence()
				if seq == last {
					continue
				}
				last = seq
				text, data := launcherui.ReadRecent(ctx, s.clipboardWindow.Load(), seq, images)
				if text != "" || len(data) > 0 {
					select {
					case stream <- clipboardshelf.Draft{Text: text, PNG: data}:
					case <-ctx.Done():
						return
					}
				}
			}
		}
	}()
	return func() {}, nil
}
