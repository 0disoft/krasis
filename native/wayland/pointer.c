// Pointer and keyboard InputCapture client. The resident owns peer trust and leases.
// stdin/stdout are private pipes to the resident, never a network listener.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <glib-unix.h>
#include <libei.h>
#include <libportal/inputcapture.h>
#include <linux/input-event-codes.h>
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "restore-token.h"

static struct {
    int (*version)(XdpPortal *, GCancellable *, GError **);
    void (*create)(XdpPortal *, GCancellable *, GAsyncReadyCallback, gpointer);
    XdpInputCaptureSession *(*create_finish)(XdpPortal *, GAsyncResult *, GError **);
    void (*set_persistence)(XdpInputCaptureSession *, guint);
    void (*set_token)(XdpInputCaptureSession *, const char *);
    const char *(*get_token)(XdpInputCaptureSession *);
    void (*start)(XdpInputCaptureSession *, XdpParent *, XdpInputCapability,
                  GCancellable *, GAsyncReadyCallback, gpointer);
    gboolean (*start_finish)(XdpInputCaptureSession *, GAsyncResult *, GError **);
} capture_v2;
static const XdpInputCapability capture_devices = XDP_INPUT_CAPABILITY_POINTER | XDP_INPUT_CAPABILITY_KEYBOARD;
static char *token_path;
static XdpInputCaptureSession *session;
static struct ei *receiver;
static guint width, height, activation;
static gint left, top;
static gboolean vertical_edge, high_edge, enabled, granted, report_permission, configure_for_enable, pause_after_barrier;
static guint held_buttons, held_keys;
static gboolean key_down[KEY_CNT];
static int rearm, band_start, band_end;
static double frame_dx, frame_dy;
static int frame_steps_x, frame_steps_y;
static double fraction_x, fraction_y, scroll_x, scroll_y;
static guint lease_timer;
static XdpInputCapturePointerBarrier *configured_barrier;
static void configure_barrier(void);

static void fail(const char *reason) {
    fprintf(stderr, "Krasis Wayland: %s\n", reason);
    exit(EXIT_FAILURE); // Closing the portal bus connection releases capture.
}
static gboolean timed_out(gpointer unused) {
    fail("capture authorization timed out");
    return G_SOURCE_REMOVE;
}
static void stop_timer(void) {
    if (lease_timer)
        g_source_remove(lease_timer);
    lease_timer = 0;
}
static void activated(XdpInputCaptureSession *s, guint id, GVariant *options, gpointer unused) {
    guint barrier = 0;
    double x, y;
    // An activation signal can already be queued when the resident pauses.
    if (!enabled)
        return;
    if (activation || !id || !g_variant_lookup(options, "barrier_id", "u", &barrier) ||
        barrier != 1 || !g_variant_lookup(options, "cursor_position", "(dd)", &x, &y) ||
        (!isfinite(x) || !isfinite(y)))
        fail("unexpected barrier activation");
    activation = id;
    fraction_x = fraction_y = scroll_x = scroll_y = 0;
    frame_dx = frame_dy = frame_steps_x = frame_steps_y = 0;
    granted = FALSE;
    held_buttons = held_keys = 0;
    memset(key_down, 0, sizeof(key_down));
    lease_timer = g_timeout_add_seconds(3, timed_out, NULL);
    const double along = vertical_edge ? x - left : y - top;
    const int span = vertical_edge ? (int)width : (int)height;
    printf("edge %u %d\n", id, (int)CLAMP(along, 0, span - 1));
}
static void deactivated(XdpInputCaptureSession *s, guint id, GVariant *options, gpointer unused) {
    if (activation == id && id)
        fail("capture revoked by compositor");
}
static void invalidated(gpointer unused, ...) { fail("portal session or display zones changed"); }
static void disabled(gpointer unused, ...) {
    if (enabled)
        fail("capture disabled by compositor");
}

static void delta(const char *kind, double dx, double dy, double *rx, double *ry) {
    *rx += dx;
    *ry += dy;
    if (!isfinite(*rx) || !isfinite(*ry) || fabs(*rx) > 32767 || fabs(*ry) > 32767)
        fail("pointer delta out of range");
    int x = (int)*rx, y = (int)*ry;
    *rx -= x;
    *ry -= y;
    if (x || y)
        printf("%s %d %d\n", kind, x, y);
}
static void input_event(struct ei_event *event) {
    enum ei_event_type type = ei_event_get_type(event);
    if (type == EI_EVENT_DISCONNECT || type == EI_EVENT_SEAT_REMOVED)
        fail("compositor input device disconnected");
    if (type == EI_EVENT_SEAT_ADDED) {
        ei_seat_bind_capabilities(ei_event_get_seat(event), EI_DEVICE_CAP_POINTER,
                                  EI_DEVICE_CAP_BUTTON, EI_DEVICE_CAP_SCROLL, EI_DEVICE_CAP_KEYBOARD, NULL);
        return;
    }
    struct ei_device *device = ei_event_get_device(event);
    if (!device)
        return;
    if (type == EI_EVENT_DEVICE_START_EMULATING) {
        ei_device_set_user_data(device, GUINT_TO_POINTER(ei_event_emulating_get_sequence(event)));
        return;
    }
    if (type == EI_EVENT_DEVICE_STOP_EMULATING || type == EI_EVENT_DEVICE_PAUSED ||
        type == EI_EVENT_DEVICE_REMOVED) {
        if (activation && GPOINTER_TO_UINT(ei_device_get_user_data(device)) == activation)
            fail("active input device stopped");
        ei_device_set_user_data(device, NULL);
        return;
    }
    if (!activation || GPOINTER_TO_UINT(ei_device_get_user_data(device)) != activation)
        return;
    if (type == EI_EVENT_KEYBOARD_KEY) {
        guint key = ei_event_keyboard_get_key(event);
        gboolean pressed = ei_event_keyboard_get_key_is_press(event);
        if (key >= KEY_CNT || pressed == key_down[key])
            return;
        key_down[key] = pressed;
        if (pressed)
            held_keys++;
        else
            held_keys--;
        if (granted)
            printf("key %u %d\n", key, pressed);
        return;
    }
    if (type == EI_EVENT_BUTTON_BUTTON) {
        guint button = ei_event_button_get_button(event);
        if (button < BTN_LEFT || button > BTN_EXTRA)
            return;
        guint bit = 1u << (button - BTN_LEFT);
        gboolean pressed = ei_event_button_get_is_press(event);
        if (pressed == !!(held_buttons & bit))
            return;
        if (pressed)
            held_buttons |= bit;
        else
            held_buttons &= ~bit;
        if (granted)
            printf("button %u %d\n", button - BTN_LEFT + 1, pressed);
        return;
    }
    if (!granted)
        return;
    switch (type) {
    case EI_EVENT_POINTER_MOTION:
        delta("move", ei_event_pointer_get_dx(event), ei_event_pointer_get_dy(event), &fraction_x,
              &fraction_y);
        break;
    case EI_EVENT_SCROLL_DELTA:
        frame_dx = ei_event_scroll_get_dx(event) * 8;
        frame_dy = -ei_event_scroll_get_dy(event) * 8;
        break;
    case EI_EVENT_SCROLL_DISCRETE:
        frame_steps_x = ei_event_scroll_get_discrete_dx(event);
        frame_steps_y = ei_event_scroll_get_discrete_dy(event);
        break;
    case EI_EVENT_FRAME:
        // One wheel action may have both continuous and v120 data in a frame.
        delta("wheel", frame_steps_x ? frame_steps_x : frame_dx,
              frame_steps_y ? -(double)frame_steps_y : frame_dy, &scroll_x, &scroll_y);
        frame_steps_x = frame_steps_y = 0;
        frame_dx = frame_dy = 0;
        break;
    default:
        break;
    }
}
static gboolean dispatch_ei(gint fd, GIOCondition condition, gpointer unused) {
    if (condition & (G_IO_HUP | G_IO_ERR))
        fail("EIS closed");
    ei_dispatch(receiver);
    struct ei_event *event;
    while ((event = ei_get_event(receiver))) {
        input_event(event);
        ei_event_unref(event);
    }
    return G_SOURCE_CONTINUE;
}
static gboolean command(GIOChannel *channel, GIOCondition flags, gpointer unused) {
    gchar *line = NULL;
    if (flags & (G_IO_HUP | G_IO_ERR))
        exit(0);
    if (g_io_channel_read_line(channel, &line, NULL, NULL, NULL) != G_IO_STATUS_NORMAL)
        exit(0);
    guint id;
    int y;
    if (session && !enabled && !configured_barrier && strcmp(line, "enable\n") == 0) {
        configure_for_enable = TRUE;
        configure_barrier();
    } else if (session && strcmp(line, "pause\n") == 0) {
        // Disable removes compositor-owned barriers and releases any active grab.
        configure_for_enable = FALSE;
        if (enabled) {
            enabled = FALSE;
            stop_timer();
            activation = 0;
            granted = FALSE;
            xdp_input_capture_session_disable(session);
        }
        if (configured_barrier)
            pause_after_barrier = TRUE;
        else
            puts("paused 0 0");
    } else if (sscanf(line, "grant %u", &id) == 1 && id && activation == id) {
        if (granted || held_buttons || held_keys)
            fail("input held or duplicate capture grant");
        granted = TRUE;
        stop_timer();
    } else if (sscanf(line, "release %u %d", &id, &y) == 2 && id && activation == id) {
        stop_timer();
        activation = 0;
        const int extent = vertical_edge ? (int)height : (int)width;
        const int span = vertical_edge ? (int)width : (int)height;
        const int normal = high_edge ? extent - 1 - rearm : rearm;
        const int along = CLAMP(y, 0, span - 1);
        xdp_input_capture_session_release_at(session, id, (double)left + (vertical_edge ? along : normal),
                                             (double)top + (vertical_edge ? normal : along));
    } else
        fail("out-of-order resident command");
    g_free(line);
    return G_SOURCE_CONTINUE;
}
static void barriers_ready(GObject *source, GAsyncResult *res, gpointer unused) {
    GError *error = NULL;
    GList *failed = xdp_input_capture_session_set_pointer_barriers_finish(session, res, &error);
    gboolean active = FALSE;
    g_object_get(configured_barrier, "is-active", &active, NULL);
    g_clear_object(&configured_barrier);
    if (error || failed || !active)
        fail("pointer barrier rejected");
    if (pause_after_barrier) {
        pause_after_barrier = FALSE;
        puts("paused 0 0");
    } else if (configure_for_enable) {
        configure_for_enable = FALSE;
        enabled = TRUE;
        xdp_input_capture_session_enable(session);
        puts("enabled 0 0");
    } else if (unused == NULL) {
        printf("ready %u %u\n", width, height);
    }
}

static gint partial_endpoint(int percent, gint span) {
    // Same two rounds as EdgeSpan.Capture and EdgeHeight.Coordinate.
    const gint64 normalized = (percent * 65535 + 50) / 100;
    return (gint)((normalized * (span - 1) + 32767) / 65535);
}

static void configure_barrier(void) {
    const gint extent = vertical_edge ? (gint)height : (gint)width;
    const gint span = vertical_edge ? (gint)width : (gint)height;
    const gint normal = (vertical_edge ? top : left) + (high_edge ? extent : 0);
    const gint start = vertical_edge ? left : top;
    // Match the shared boundary guard and let GNOME own its hot corners.
    const gint inset = span / 50;
    const gint first = start + (band_end ? partial_endpoint(band_start, span) : inset);
    const gint last = start + (band_end ? partial_endpoint(band_end, span) : span - 1 - inset);
    if (first >= last)
        fail("configured pointer barrier has no usable segment");
    GObject *barrier = g_object_new(XDP_TYPE_INPUT_CAPTURE_POINTER_BARRIER, "id", 1u,
                                    "x1", vertical_edge ? first : normal, "y1", vertical_edge ? normal : first,
                                    "x2", vertical_edge ? last : normal, "y2", vertical_edge ? normal : last, NULL);
    configured_barrier = XDP_INPUT_CAPTURE_POINTER_BARRIER(barrier);
    GList *barriers = g_list_append(NULL, barrier);
    xdp_input_capture_session_set_pointer_barriers(session, barriers, NULL, barriers_ready,
                                                  GINT_TO_POINTER(configure_for_enable));
}

static void session_ready(void) {
    GError *error = NULL;
    if (report_permission)
        puts("permission_finished 0 0");
    if (!session)
        fail("input capture permission denied or unavailable");
    GList *zones = xdp_input_capture_session_get_zones(session);
    if (!zones || zones->next)
        fail("one active display required");
    g_object_get(zones->data, "width", &width, "height", &height, "x", &left, "y", &top, NULL);
    if ((vertical_edge ? height : width) <= (guint)rearm || width < 3 || height < 3 || width > 32767 || height > 32767 ||
        (gint64)left + width > G_MAXINT || (gint64)top + height > G_MAXINT)
        fail("unsupported display geometry");
    g_signal_connect(session, "activated", G_CALLBACK(activated), NULL);
    g_signal_connect(session, "deactivated", G_CALLBACK(deactivated), NULL);
    g_signal_connect_swapped(session, "disabled", G_CALLBACK(disabled), NULL);
    g_signal_connect_swapped(session, "zones-changed", G_CALLBACK(invalidated), NULL);
    g_signal_connect_swapped(xdp_input_capture_session_get_session(session), "closed",
                             G_CALLBACK(invalidated), NULL);
    int fd = xdp_input_capture_session_connect_to_eis(session, &error);
    if (fd < 0)
        fail("cannot connect to portal EIS");
    receiver = ei_new_receiver(NULL);
    if (!receiver || ei_setup_backend_fd(receiver, fd) != 0)
        fail("EIS setup failed");
    g_unix_fd_add(ei_get_fd(receiver), G_IO_IN | G_IO_ERR | G_IO_HUP, dispatch_ei, NULL);
    configure_barrier();
}
static void capture_v1_ready(GObject *source, GAsyncResult *result, gpointer unused) {
    session = xdp_portal_create_input_capture_session_finish(XDP_PORTAL(source), result, NULL);
    session_ready();
}

static void capture_v2_started(GObject *source, GAsyncResult *result, gpointer unused) {
    if (!capture_v2.start_finish(session, result, NULL))
        fail("input capture permission denied or unavailable");
    save_restore_token(token_path, capture_v2.get_token(session));
    session_ready();
}

static void capture_v2_created(GObject *source, GAsyncResult *result, gpointer unused) {
    session = capture_v2.create_finish(XDP_PORTAL(source), result, NULL);
    if (!session)
        fail("cannot create input capture session");
    g_autofree char *previous = load_restore_token(token_path);
    if (token_path)
        capture_v2.set_persistence(session, 2); // persist until revoked in the portal
    if (previous)
        capture_v2.set_token(session, previous);
    if (report_permission)
        puts("permission_pending 0 0");
    capture_v2.start(session, NULL, capture_devices, NULL, capture_v2_started, NULL);
}

static gboolean supports_capture_v2(XdpPortal *portal) {
    capture_v2.version = dlsym(RTLD_DEFAULT, "xdp_portal_get_input_capture_version_sync");
    capture_v2.create = dlsym(RTLD_DEFAULT, "xdp_portal_create_input_capture_session2");
    capture_v2.create_finish = dlsym(RTLD_DEFAULT, "xdp_portal_create_input_capture_session2_finish");
    capture_v2.set_persistence = dlsym(RTLD_DEFAULT, "xdp_input_capture_session_set_session_persistence");
    capture_v2.set_token = dlsym(RTLD_DEFAULT, "xdp_input_capture_session_set_restore_token");
    capture_v2.get_token = dlsym(RTLD_DEFAULT, "xdp_input_capture_session_get_restore_token");
    capture_v2.start = dlsym(RTLD_DEFAULT, "xdp_input_capture_session_start");
    capture_v2.start_finish = dlsym(RTLD_DEFAULT, "xdp_input_capture_session_start_finish");
    return capture_v2.version && capture_v2.create && capture_v2.create_finish && capture_v2.set_persistence &&
           capture_v2.set_token && capture_v2.get_token && capture_v2.start && capture_v2.start_finish &&
           capture_v2.version(portal, NULL, NULL) >= 2;
}

int main(int argc, char **argv) {
    if ((argc != 3 && argc != 5) || (strcmp(argv[1], "LEFT") && strcmp(argv[1], "RIGHT") &&
                      strcmp(argv[1], "TOP") && strcmp(argv[1], "BOTTOM")))
        return 2;
    char *end = NULL;
    long inset = strtol(argv[2], &end, 10);
    if (!end || *end || inset < 1 || inset > 32766)
        return 2;
    rearm = (int)inset;
    if (argc == 5) {
        const long first = strtol(argv[3], &end, 10);
        if (end == argv[3] || *end || first < 2 || first > 93)
            return 2;
        const long last = strtol(argv[4], &end, 10);
        if (end == argv[4] || *end || last < first + 5 || last > 98)
            return 2;
        band_start = (int)first;
        band_end = (int)last;
    }
    vertical_edge = strcmp(argv[1], "TOP") == 0 || strcmp(argv[1], "BOTTOM") == 0;
    high_edge = strcmp(argv[1], "RIGHT") == 0 || strcmp(argv[1], "BOTTOM") == 0;
    setvbuf(stdout, NULL, _IOLBF, 0);
    GIOChannel *in = g_io_channel_unix_new(0);
    g_io_add_watch(in, G_IO_IN | G_IO_HUP | G_IO_ERR, command, NULL);
    XdpPortal *portal = xdp_portal_new();
    report_permission = g_strcmp0(g_getenv("KRASIS_WAYLAND_REPORT_PERMISSION"), "1") == 0;
    if (supports_capture_v2(portal)) {
        token_path = restore_path("wayland-capture.restore");
        capture_v2.create(portal, NULL, capture_v2_created, NULL);
    } else {
        if (report_permission)
            puts("permission_pending 0 0");
        xdp_portal_create_input_capture_session(portal, NULL, capture_devices, NULL, capture_v1_ready, NULL);
    }
    g_main_loop_run(g_main_loop_new(NULL, FALSE));
    return 0;
}
