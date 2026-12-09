//go:build linux && desktop && cgo

package workspacehost

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>
#include <stdlib.h>

static gboolean set_shelf_clipboard(const char *mime, const char *text, const void *png, gsize size) {
	GdkDisplay *display = gdk_display_get_default();
	if (display == NULL)
		return FALSE;

	GBytes *marker = g_bytes_new_static("1", 1);
	GdkContentProvider *providers[2];
	providers[0] = gdk_content_provider_new_for_bytes(mime, marker);
	g_bytes_unref(marker);

	if (size != 0) {
		GBytes *data = g_bytes_new(png, size);
		providers[1] = gdk_content_provider_new_for_bytes("image/png", data);
		g_bytes_unref(data);
	} else {
		providers[1] = gdk_content_provider_new_typed(G_TYPE_STRING, text);
	}

	GdkContentProvider *content = gdk_content_provider_new_union(providers, 2);
	gboolean ok = gdk_clipboard_set_content(gdk_display_get_clipboard(display), content);
	g_object_unref(content);
	return ok;
}
*/
import "C"

import (
	"context"
	"errors"
	"time"
	"unsafe"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *WorkspaceService) writeShelfClipboard(draft clipboardshelf.Draft) string {
	// On Linux the resident agent owns the sharing readers. A surviving
	// pre-shelf agent would not recognize the clipboard's local-only MIME type.
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return "unavailable"
	}
	agent, err := client.Runtime(ctx)
	if err != nil {
		return "unavailable"
	}
	if agent.Generation < 599 {
		return "update_agent"
	}

	s.clipGate.Lock()
	defer s.clipGate.Unlock()
	marker := C.CString(clipboardshelf.PrivateMIME)
	defer C.free(unsafe.Pointer(marker))
	text := C.CString(draft.Text)
	defer C.free(unsafe.Pointer(text))
	return shelfCode(clipboardshelf.PublishLocalCopy(s.base, draft, func() error {
		return application.InvokeSyncWithError(func() error {
			if C.set_shelf_clipboard(marker, text, unsafe.Pointer(unsafe.SliceData(draft.PNG)), C.gsize(len(draft.PNG))) == 0 {
				return errors.New("could not set the local clipboard")
			}
			return nil
		})
	}))
}
