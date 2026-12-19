//go:build desktop && cgo

package workspacehost

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>
#include <stdint.h>
extern void krasisRecent(uintptr_t, void*, int, int);

// All callbacks and disposal run on the GTK main context. Each pending
// read owns its cancellation token, never a pointer to the watcher.
typedef struct { uintptr_t handle; gboolean images; gulong signal; GdkClipboard *clipboard; GCancellable *pending; } RecentWatch;
typedef struct { uintptr_t handle; gboolean png; GCancellable *cancel; GInputStream *input; GByteArray *bytes; } RecentRead;

static void recent_free(RecentRead *r){
 g_clear_object(&r->input);
 g_object_unref(r->cancel);
 g_byte_array_unref(r->bytes);
 g_free(r);
}
static void recent_chunk(GObject *source,GAsyncResult *res,gpointer data){
 RecentRead *r=data;
 GBytes *chunk=g_input_stream_read_bytes_finish(r->input,res,NULL);
 if(chunk && !g_cancellable_is_cancelled(r->cancel)){
  gsize n=0;
  const guint8 *p=g_bytes_get_data(chunk,&n);
  if(n==0 && r->bytes->len) krasisRecent(r->handle,r->bytes->data,r->bytes->len,r->png);
  if(n && n+r->bytes->len <= (r->png ? 8388608 : 65536)){
   g_byte_array_append(r->bytes,p,n);
   g_bytes_unref(chunk);
   g_input_stream_read_bytes_async(r->input,65536,G_PRIORITY_DEFAULT,r->cancel,recent_chunk,r);
   return;
  }
 }
 if(chunk) g_bytes_unref(chunk);
 recent_free(r);
}
static void recent_open(GObject *source,GAsyncResult *res,gpointer data){
 RecentRead *r=data;
 r->input=gdk_clipboard_read_finish(GDK_CLIPBOARD(source),res,NULL,NULL);
 if(!r->input || g_cancellable_is_cancelled(r->cancel)){recent_free(r);return;}
 g_input_stream_read_bytes_async(r->input,65536,G_PRIORITY_DEFAULT,r->cancel,recent_chunk,r);
}
static void recent_cancel(RecentWatch *w){
 if(w->pending) g_cancellable_cancel(w->pending);
 g_clear_object(&w->pending);
}
static void recent_changed(GdkClipboard *cb,gpointer data){
 RecentWatch *w=data;
 recent_cancel(w);
 GdkContentFormats *f=gdk_clipboard_get_formats(cb);
 if(gdk_clipboard_is_local(cb) || gdk_content_formats_contain_mime_type(f,"application/x-krasis-local-clipboard") ||
    gdk_content_formats_contain_mime_type(f,"application/x-krasis-remote-clipboard") ||
    gdk_content_formats_contain_mime_type(f,"x-kde-passwordManagerHint") ||
    gdk_content_formats_contain_mime_type(f,"text/uri-list")) return;
 static const char *png[]={"image/png",NULL};
 static const char *txt[]={"text/plain;charset=utf-8","text/plain","UTF8_STRING",NULL};
 gboolean image=gdk_content_formats_contain_mime_type(f,png[0]);
 if(image && !w->images) return;
 if(!image && !gdk_content_formats_contain_mime_type(f,txt[0]) && !gdk_content_formats_contain_mime_type(f,txt[1]) && !gdk_content_formats_contain_mime_type(f,txt[2])) return;
 RecentRead *r=g_new0(RecentRead,1);
 w->pending=g_cancellable_new();
 r->cancel=g_object_ref(w->pending);
 r->bytes=g_byte_array_new();
 r->handle=w->handle;
 r->png=image;
 gdk_clipboard_read_async(cb,image?png:txt,G_PRIORITY_DEFAULT,r->cancel,recent_open,r);
}
static RecentWatch* recent_start(uintptr_t handle,int images){
 GdkDisplay *d=gdk_display_get_default();
 if(!d) return NULL;
 RecentWatch *w=g_new0(RecentWatch,1);
 w->handle=handle;
 w->images=images;
 w->clipboard=g_object_ref(gdk_display_get_clipboard(d));
 w->signal=g_signal_connect(w->clipboard,"changed",G_CALLBACK(recent_changed),w);
 return w;
}
static void recent_stop(RecentWatch *w){
 g_signal_handler_disconnect(w->clipboard,w->signal);
 recent_cancel(w);
 g_object_unref(w->clipboard);
 g_free(w);
}
*/
import "C"

import (
	"context"
	"errors"
	"runtime/cgo"
	"unsafe"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//export krasisRecent
func krasisRecent(handle C.uintptr_t, data unsafe.Pointer, size, image C.int) {
	stream := cgo.Handle(handle).Value().(chan<- clipboardshelf.Draft)
	var d clipboardshelf.Draft
	if image != 0 {
		d.PNG = C.GoBytes(data, size)
	} else {
		d.Text = C.GoStringN((*C.char)(data), size)
	}
	select {
	case stream <- d:
	default:
	}
}

func (s *WorkspaceService) watchRecent(ctx context.Context, images bool, stream chan<- clipboardshelf.Draft) (func(), error) {
	h := cgo.NewHandle(stream)
	var w *C.RecentWatch
	var png C.int
	if images {
		png = 1
	}
	err := application.InvokeSyncWithError(func() error {
		w = C.recent_start(C.uintptr_t(h), png)
		if w == nil {
			return errors.New("clipboard unavailable")
		}
		return nil
	})
	if err != nil {
		h.Delete()
		return nil, err
	}
	return func() { application.InvokeAsync(func() { C.recent_stop(w); h.Delete() }) }, nil
}
