package launcherui

import (
	"bytes"
	"context"
	"image/png"
	"runtime"

	"github.com/0disoft/krasis/internal/peerupdate"
)

func RecentSequence() uintptr { return clipboardSequence() }

// Only inspect a new selection. The shared readers reject file drops,
// monitor exclusions, shelf copies and Krasis remote selections.
func ReadRecent(ctx context.Context, hwnd, seq uintptr, images bool) (string, []byte) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if seq == 0 || seq != clipboardSequence() || ctx.Err() != nil {
		return "", nil
	}
	// Respect applications that set an explicit Windows history policy.
	if clipboardHasFormat(clipboardFormat("CanIncludeInClipboardHistory")) {
		return "", nil
	}
	if images {
		kind, buf, n, present, err := readClipboardImage(hwnd)
		if n != seq {
			return "", nil
		}
		if present {
			if err != nil {
				return "", nil
			}
			if kind == "png" {
				return "", buf
			}
			img, err := peerupdate.DecodeOwnedClipboardDIB(ctx, buf)
			if err != nil || img.Bounds().Dx()*img.Bounds().Dy() > 8<<20 {
				return "", nil
			}
			var out bytes.Buffer
			if png.Encode(&out, img) != nil {
				return "", nil
			}
			return "", out.Bytes()
		}
	}
	text, n, err := readClipboardText(hwnd)
	if err != nil || n != seq {
		return "", nil
	}
	return text, nil
}
