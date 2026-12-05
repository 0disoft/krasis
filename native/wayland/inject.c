// Input-only RemoteDesktop portal client. The resident owns the authenticated
// lease. This process owns the virtual devices and dies when its pipe closes.
#define _GNU_SOURCE
#include <glib-unix.h>
#include <libei.h>
#include <libportal/portal.h>
#include <linux/input-event-codes.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "restore-token.h"

static XdpSession *session;
static char *token_path;
static struct ei *sender;
static struct ei_device *pointer, *buttons, *scroll, *keyboard;
static unsigned width, height;
static int left, top;
static gboolean ready;

static void failed(const char *reason) {
    fprintf(stderr, "Krasis Wayland input: %s\n", reason);
    exit(EXIT_FAILURE); // EIS client teardown removes all its virtual devices.
}

static void closed(void) { failed("remote input permission revoked"); }

static void device_event(struct ei_event *event) {
    enum ei_event_type type = ei_event_get_type(event);
    struct ei_device *device = ei_event_get_device(event);
    if (type == EI_EVENT_DISCONNECT || type == EI_EVENT_SEAT_REMOVED)
        failed("compositor input connection closed");
    if (type == EI_EVENT_SEAT_ADDED) {
        ei_seat_bind_capabilities(ei_event_get_seat(event), EI_DEVICE_CAP_POINTER_ABSOLUTE,
                                  EI_DEVICE_CAP_POINTER, EI_DEVICE_CAP_BUTTON,
                                  EI_DEVICE_CAP_SCROLL, EI_DEVICE_CAP_KEYBOARD, NULL);
    } else if (type == EI_EVENT_DEVICE_PAUSED || type == EI_EVENT_DEVICE_REMOVED) {
        if (device == pointer || device == buttons || device == scroll || device == keyboard)
            failed("compositor removed an input device");
    } else if (type == EI_EVENT_DEVICE_RESUMED) {
        gboolean use = FALSE;
        if (!pointer && ei_device_has_capability(device, EI_DEVICE_CAP_POINTER_ABSOLUTE)) {
            struct ei_region *region = ei_device_get_region(device, 0);
            if (!region || ei_device_get_region(device, 1))
                failed("one absolute input region required");
            width = ei_region_get_width(region);
            height = ei_region_get_height(region);
            left = ei_region_get_x(region);
            top = ei_region_get_y(region);
            if (width < 3 || width > 32767 || height < 3 || height > 32767 ||
                (gint64)left + width > G_MAXINT || (gint64)top + height > G_MAXINT)
                failed("unsupported input region");
            pointer = ei_device_ref(device);
            use = TRUE;
        }
        if (!buttons && ei_device_has_capability(device, EI_DEVICE_CAP_BUTTON)) {
            buttons = ei_device_ref(device);
            use = TRUE;
        }
        if (!scroll && ei_device_has_capability(device, EI_DEVICE_CAP_SCROLL)) {
            scroll = ei_device_ref(device);
            use = TRUE;
        }
        if (!keyboard && ei_device_has_capability(device, EI_DEVICE_CAP_KEYBOARD)) {
            keyboard = ei_device_ref(device);
            use = TRUE;
        }
        if (use)
            ei_device_start_emulating(device, 1);
        if (!ready && pointer && buttons && scroll && keyboard) {
            ready = TRUE;
            printf("ready %u %u\n", width, height);
        }
    }
}

static gboolean receive_eis(gint fd, GIOCondition condition, gpointer data) {
    if (condition & (G_IO_ERR | G_IO_HUP))
        failed("EIS closed");
    ei_dispatch(sender);
    struct ei_event *event;
    while ((event = ei_get_event(sender))) {
        device_event(event);
        ei_event_unref(event);
    }
    return G_SOURCE_CONTINUE;
}

static gboolean input(GIOChannel *channel, GIOCondition condition, gpointer data) {
    if (condition & (G_IO_ERR | G_IO_HUP))
        exit(0);
    g_autofree gchar *line = NULL;
    if (g_io_channel_read_line(channel, &line, NULL, NULL, NULL) != G_IO_STATUS_NORMAL)
        exit(0);
    char kind[12], extra;
    int x, y;
    if (!ready || sscanf(line, "%11s %d %d %c", kind, &x, &y, &extra) != 3)
        failed("invalid resident input command");
    struct ei_device *device;
    if (!strcmp(kind, "move") && x >= 0 && x < (int)width && y >= 0 && y < (int)height) {
        // Keep the virtual pointer inside the capture barrier. The resident
        // uses the requested edge coordinate for its return hysteresis.
        device = pointer;
        ei_device_pointer_motion_absolute(device, left + CLAMP(x, 1, (int)width - 2), top + y);
    } else if (!strcmp(kind, "key") && x > 0 && x < KEY_CNT && (y == 0 || y == 1)) {
        device = keyboard;
        ei_device_keyboard_key(device, x, y);
    } else if (!strcmp(kind, "button") && x >= BTN_LEFT && x <= BTN_EXTRA && (y == 0 || y == 1)) {
        device = buttons;
        ei_device_button_button(device, x, y);
    } else if (!strcmp(kind, "wheel") && x >= -32767 && x <= 32767 && y >= -32767 && y <= 32767) {
        device = scroll;
        ei_device_scroll_delta(device, (double)x / 8, -(double)y / 8);
    } else {
        failed("unsupported resident input command");
    }
    ei_device_frame(device, ei_now(sender));
    puts("ok 0 0");
    return G_SOURCE_CONTINUE;
}

static void started(GObject *source, GAsyncResult *result, gpointer data) {
    GError *error = NULL;
    if (!xdp_session_start_finish(session, result, &error) ||
        (xdp_session_get_devices(session) & (XDP_DEVICE_POINTER | XDP_DEVICE_KEYBOARD)) !=
         (XDP_DEVICE_POINTER | XDP_DEVICE_KEYBOARD))
        failed("keyboard and pointer permission not granted");
    g_autofree char *token = xdp_session_get_restore_token(session);
    save_restore_token(token_path, token);
    int fd = xdp_session_connect_to_eis(session, &error);
    sender = ei_new_sender(NULL);
    if (fd < 0 || !sender || ei_setup_backend_fd(sender, fd) != 0)
        failed("cannot connect to portal EIS");
    g_unix_fd_add(ei_get_fd(sender), G_IO_IN | G_IO_ERR | G_IO_HUP, receive_eis, NULL);
    puts("permission_finished 0 0");
}

static void created(GObject *source, GAsyncResult *result, gpointer data) {
    GError *error = NULL;
    session = xdp_portal_create_remote_desktop_session_finish(XDP_PORTAL(source), result, &error);
    if (!session)
        failed("remote input portal unavailable");
    g_signal_connect(session, "closed", G_CALLBACK(closed), NULL);
    puts("permission_pending 0 0");
    xdp_session_start(session, NULL, NULL, started, NULL);
}

int main(void) {
    setvbuf(stdout, NULL, _IOLBF, 0);
    g_io_add_watch(g_io_channel_unix_new(0), G_IO_IN | G_IO_ERR | G_IO_HUP, input, NULL);
    XdpPortal *portal = xdp_portal_new();
    token_path = restore_path("wayland-receiver.restore");
    g_autofree char *previous = load_restore_token(token_path);
    xdp_portal_create_remote_desktop_session_full(portal, XDP_DEVICE_POINTER | XDP_DEVICE_KEYBOARD,
        XDP_OUTPUT_NONE, XDP_REMOTE_DESKTOP_FLAG_NONE, XDP_CURSOR_MODE_HIDDEN,
        token_path ? XDP_PERSIST_MODE_PERSISTENT : XDP_PERSIST_MODE_NONE, previous, NULL, created, NULL);
    g_main_loop_run(g_main_loop_new(NULL, FALSE));
    return 0;
}
