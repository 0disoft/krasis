package residentagent

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/0disoft/krasis/internal/linuxclipboard"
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
