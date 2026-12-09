package residentagent

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/0disoft/krasis/internal/linuxclipboard"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/wininput"
)

func startDesktopClipboard(parent context.Context, paths productidentity.Paths, updates *peerupdate.Manager) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if wininput.IsWaylandSession() {
			linuxclipboard.RunWayland(ctx, paths.Control, paths.Root, updates, func(err error) {
				fmt.Fprintln(os.Stderr, "clipboard_portal:", err)
			})
			return
		}
		for ctx.Err() == nil {
			err := linuxclipboard.Run(ctx, linuxclipboard.Options{ControlDirectory: paths.Control})
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, "clipboard_unavailable: X11 clipboard bridge stopped")
			}
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}

// Native Wayland may re-offer clipboard content without the shelf marker after
// the source window exits. Suppress matching payloads at the outbound boundary.
func (o *Operations) privateShelfClipboard(r localapi.ClipboardRequest) bool {
	if o.localAppData == "" || (r.Text == nil && r.Format != "png") {
		return false
	}
	var text string
	if r.Text != nil {
		text = *r.Text
	}
	matches, err := clipboardshelf.MatchesLocalCopy(o.localAppData, text, r.Data)
	return err != nil || matches
}
