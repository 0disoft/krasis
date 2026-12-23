// Pointer and keyboard InputCapture client. The resident owns peer trust and leases.
// stdin/stdout are private pipes to the resident, never a network listener.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <gio/gio.h>
#include <glib-unix.h>
#include <libei.h>
#include <libportal/inputcapture.h>
#include <linux/input-event-codes.h>
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "restore-token.h"
#include "monitor-region.h"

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
static int token_directory = -1;
static const char token_name[] = "wayland-capture.restore";
static XdpInputCaptureSession *session;
static struct ei *receiver;
static guint width, height, activation;
static gint left, top;
struct edge_config {
    gboolean vertical, high;
    int rearm, band_start, band_end;
};

static struct edge_config edges[2];
static guint edge_count = 1, active_barrier;
static gboolean allow_dual, awaiting_monitor_selection;
static monitor_region monitor_zones[2];
static gboolean report_health;
static gboolean enabled, granted, report_permission, configure_for_enable, pause_after_barrier;
static gboolean alternate_dirty;
static guint pointer_sequence, keyboard_sequence, keyboard_modifiers, dirty_sequence;
static int alternate_along;
static guint held_buttons, held_keys;
static gboolean key_down[KEY_CNT];
static GSettings *keyboard_settings;
static guint repeat_timer, repeat_key, repeat_interval;
static double frame_dx, frame_dy;
static int frame_steps_x, frame_steps_y;
static double fraction_x, fraction_y, scroll_x, scroll_y;
static guint lease_timer;
static XdpInputCapturePointerBarrier *configured_barriers[2];
static void configure_barrier(void);
static void prepare_zone(const monitor_region *monitor);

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
static void stop_key_repeat(void) {
    if (repeat_timer)
        g_source_remove(repeat_timer);
    repeat_timer = repeat_key = 0;
}
static gboolean repeat_key_down(gpointer unused) {
    if (!granted || !activation || keyboard_sequence != activation || !key_down[repeat_key] ||
        !g_settings_get_boolean(keyboard_settings, "repeat")) {
        repeat_timer = repeat_key = 0;
        return G_SOURCE_REMOVE;
    }
    printf("key %u 1\n", repeat_key);
    return G_SOURCE_CONTINUE;
}
static gboolean begin_key_repeat(gpointer unused) {
    if (repeat_key_down(NULL))
        repeat_timer = g_timeout_add_full(G_PRIORITY_DEFAULT_IDLE, repeat_interval, repeat_key_down, NULL, NULL);
    return G_SOURCE_REMOVE;
}
static void capture_key(guint key, gboolean pressed) {
    if (key >= KEY_CNT || pressed == key_down[key])
        return;
    key_down[key] = pressed;
    if (pressed)
        held_keys++;
    else
        held_keys--;
    if (!granted)
        return;

    // Shift and Ctrl change the meaning of a held arrow without ending its repeat.
    const gboolean caret_modifier = key == KEY_LEFTSHIFT || key == KEY_RIGHTSHIFT ||
        key == KEY_LEFTCTRL || key == KEY_RIGHTCTRL;
    if (key == repeat_key || (pressed && !caret_modifier))
        stop_key_repeat();
    printf("key %u %d\n", key, pressed);

    // EIS delivers physical transitions. Windows uses further downs for key repeat.
    if (!pressed || (key != KEY_LEFT && key != KEY_RIGHT && key != KEY_UP && key != KEY_DOWN) ||
        !keyboard_settings || !g_settings_get_boolean(keyboard_settings, "repeat"))
        return;
    repeat_interval = g_settings_get_uint(keyboard_settings, "repeat-interval");
    if (!repeat_interval)
        return;
    repeat_key = key;
    const guint delay = g_settings_get_uint(keyboard_settings, "delay");
    // Service pending physical releases and resident commands first.
    repeat_timer = g_timeout_add_full(G_PRIORITY_DEFAULT_IDLE, delay, begin_key_repeat, NULL, NULL);
}
static void release_at(guint id, const struct edge_config *edge, int y) {
    stop_key_repeat();
    activation = 0;
    active_barrier = 0;
    const int extent = edge->vertical ? (int)height : (int)width;
    const int span = edge->vertical ? (int)width : (int)height;
    const int normal = edge->high ? extent - 1 - edge->rearm : edge->rearm;
    const int along = CLAMP(y, 0, span - 1);
    xdp_input_capture_session_release_at(session, id, (double)left + (edge->vertical ? along : normal),
                                         (double)top + (edge->vertical ? normal : along));
}

static gboolean release_alternate(gpointer unused) {
    lease_timer = 0;
    const gboolean ready = !alternate_dirty && !keyboard_modifiers &&
        pointer_sequence == activation && keyboard_sequence == activation;
    release_at(activation, &edges[1], alternate_along);
    if (ready)
        printf("alternate 2 %d\n", alternate_along);
    return G_SOURCE_REMOVE;
}

static void activated(XdpInputCaptureSession *s, guint id, GVariant *options, gpointer unused) {
    guint barrier = 0;
    double x, y;
    // An activation signal can already be queued when the resident pauses.
    if (!enabled)
        return;
    if (activation || !id || !g_variant_lookup(options, "barrier_id", "u", &barrier) ||
        (barrier == 0 || barrier > edge_count) || !g_variant_lookup(options, "cursor_position", "(dd)", &x, &y) ||
        (!isfinite(x) || !isfinite(y)))
        fail("unexpected barrier activation");
    activation = id;
    active_barrier = barrier;
    fraction_x = fraction_y = scroll_x = scroll_y = 0;
    frame_dx = frame_dy = frame_steps_x = frame_steps_y = 0;
    granted = FALSE;
    held_buttons = held_keys = 0;
    memset(key_down, 0, sizeof(key_down));
    const struct edge_config *edge = &edges[barrier - 1];
    const double along = edge->vertical ? x - left : y - top;
    const int span = edge->vertical ? (int)width : (int)height;
    const int position = (int)CLAMP(along, 0, span - 1);
    if (barrier == 2) {
        // This barrier is advisory. Never grant or publish captured input.
        alternate_along = position;
        alternate_dirty = keyboard_modifiers != 0 || dirty_sequence == id;
        lease_timer = g_timeout_add(50, release_alternate, NULL);
    } else {
        lease_timer = g_timeout_add_seconds(3, timed_out, NULL);
        printf("edge %u %d\n", id, position);
    }
}
static void deactivated(XdpInputCaptureSession *s, guint id, GVariant *options, gpointer unused) {
    if (activation == id && id)
        fail("capture revoked by compositor");
}
static void invalidated(gpointer unused, ...) { fail("portal session or display zones changed"); }
static void zones_changed(gpointer unused, ...) {
    if (!allow_dual)
        fail("portal display zones changed");
    puts("geometry_changed 0 0");
    exit(EXIT_SUCCESS); // Disconnecting the EIS and portal clients retires the old capture.
}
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
        guint sequence = ei_event_emulating_get_sequence(event);
        ei_device_set_user_data(device, GUINT_TO_POINTER(sequence));
        if (ei_device_has_capability(device, EI_DEVICE_CAP_POINTER))
            pointer_sequence = sequence;
        if (ei_device_has_capability(device, EI_DEVICE_CAP_KEYBOARD))
            keyboard_sequence = sequence;
        return;
    }
    if (type == EI_EVENT_DEVICE_STOP_EMULATING || type == EI_EVENT_DEVICE_PAUSED ||
        type == EI_EVENT_DEVICE_REMOVED) {
        guint sequence = GPOINTER_TO_UINT(ei_device_get_user_data(device));
        if (activation && sequence == activation)
            fail("active input device stopped");
        if (sequence == pointer_sequence && ei_device_has_capability(device, EI_DEVICE_CAP_POINTER))
            pointer_sequence = 0;
        if (sequence == keyboard_sequence && ei_device_has_capability(device, EI_DEVICE_CAP_KEYBOARD)) {
            keyboard_sequence = 0;
            keyboard_modifiers = 0;
        }
        ei_device_set_user_data(device, NULL);
        return;
    }
    if (type == EI_EVENT_KEYBOARD_MODIFIERS)
        keyboard_modifiers = ei_event_keyboard_get_xkb_mods_depressed(event);
    const guint sequence = GPOINTER_TO_UINT(ei_device_get_user_data(device));
    const gboolean pressed = type == EI_EVENT_KEYBOARD_KEY || type == EI_EVENT_BUTTON_BUTTON ||
        type == EI_EVENT_SCROLL_DELTA || type == EI_EVENT_SCROLL_DISCRETE ||
        (type == EI_EVENT_KEYBOARD_MODIFIERS && keyboard_modifiers);
    // EIS can deliver the first input before the portal's D-Bus activation.
    if (sequence && pressed)
        dirty_sequence = sequence;
    if (!activation || sequence != activation)
        return;
    if (active_barrier == 2) {
        alternate_dirty |= pressed;
        return;
    }
    if (type == EI_EVENT_KEYBOARD_KEY) {
        capture_key(ei_event_keyboard_get_key(event), ei_event_keyboard_get_key_is_press(event));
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
    g_autofree gchar *line = NULL;
    if (flags & (G_IO_HUP | G_IO_ERR))
        exit(0);
    if (g_io_channel_read_line(channel, &line, NULL, NULL, NULL) != G_IO_STATUS_NORMAL)
        exit(0);
    guint id;
    int y;
    char extra;
    if (awaiting_monitor_selection) {
        if (sscanf(line, "select %u %c", &id, &extra) != 1 || id > 1)
            fail("invalid resident monitor selection");
        awaiting_monitor_selection = FALSE;
        prepare_zone(&monitor_zones[id]);
    } else if (session && !enabled && !configured_barriers[0] && strcmp(line, "enable\n") == 0) {
        configure_for_enable = TRUE;
        configure_barrier();
    } else if (session && strcmp(line, "pause\n") == 0) {
        // Disable removes compositor-owned barriers and releases any active grab.
        configure_for_enable = FALSE;
        if (enabled) {
            if (report_health && activation && (held_buttons || held_keys))
                puts("held 0 0");
            enabled = FALSE;
            stop_timer();
            stop_key_repeat();
            activation = active_barrier = 0;
            granted = FALSE;
            xdp_input_capture_session_disable(session);
        }
        if (configured_barriers[0])
            pause_after_barrier = TRUE;
        else
            puts("paused 0 0");
    } else if (sscanf(line, "grant %u", &id) == 1 && id && activation == id && active_barrier == 1) {
        if (granted || held_buttons || held_keys)
            fail("input held or duplicate capture grant");
        granted = TRUE;
        stop_timer();
    } else if (sscanf(line, "release %u %d", &id, &y) == 2 && id && activation == id && active_barrier == 1) {
        stop_timer();
        release_at(id, &edges[0], y);
    } else
        fail("out-of-order resident command");
    return G_SOURCE_CONTINUE;
}
static void barriers_ready(GObject *source, GAsyncResult *res, gpointer unused) {
    GError *error = NULL;
    GList *failed = xdp_input_capture_session_set_pointer_barriers_finish(session, res, &error);
    gboolean active[2] = { FALSE, FALSE };
    for (guint i = 0; i < edge_count; i++) {
        g_object_get(configured_barriers[i], "is-active", &active[i], NULL);
        g_clear_object(&configured_barriers[i]);
    }
    if (error || !active[0])
        fail("pointer barrier rejected");
    if (edge_count == 2 && !active[1]) {
        edge_count = 1;
        puts("alternate_unavailable 0 0");
    } else if (failed) {
        fail("pointer barrier rejected");
    }
    if (pause_after_barrier) {
        pause_after_barrier = FALSE;
        puts("paused 0 0");
    } else if (configure_for_enable) {
        configure_for_enable = FALSE;
        enabled = TRUE;
        xdp_input_capture_session_enable(session);
        puts("enabled 0 0");
        if (report_health)
            puts("alive 0 0");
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
    GList *barriers = NULL;
    for (guint i = 0; i < edge_count; i++) {
        const struct edge_config *edge = &edges[i];
        const gint extent = edge->vertical ? (gint)height : (gint)width;
        const gint span = edge->vertical ? (gint)width : (gint)height;
        const gint normal = (edge->vertical ? top : left) + (edge->high ? extent : 0);
        const gint start = edge->vertical ? left : top;
        // Match the shared boundary guard and let GNOME own its hot corners.
        const gint inset = span / 50;
        const gint first = start + (edge->band_end ? partial_endpoint(edge->band_start, span) : inset);
        const gint last = start + (edge->band_end ? partial_endpoint(edge->band_end, span) : span - 1 - inset);
        if (first >= last) {
            if (i == 0)
                fail("configured pointer barrier has no usable segment");
            edge_count = 1;
            puts("alternate_unavailable 0 0");
            break;
        }
        XdpInputCapturePointerBarrier *barrier = g_object_new(XDP_TYPE_INPUT_CAPTURE_POINTER_BARRIER, "id", i + 1,
            "x1", edge->vertical ? first : normal, "y1", edge->vertical ? normal : first,
            "x2", edge->vertical ? last : normal, "y2", edge->vertical ? normal : last, NULL);
        configured_barriers[i] = barrier;
        barriers = g_list_append(barriers, barrier);
    }
    xdp_input_capture_session_set_pointer_barriers(session, barriers, NULL, barriers_ready,
                                                  GINT_TO_POINTER(configure_for_enable));
}

static void prepare_zone(const monitor_region *monitor) {
    GError *error = NULL;
    width = monitor->width;
    height = monitor->height;
    left = monitor->x;
    top = monitor->y;
    if ((edges[0].vertical ? height : width) <= (guint)edges[0].rearm)
        fail("unsupported display geometry");
    if (edge_count == 2 && (edges[1].vertical ? height : width) <= (guint)edges[1].rearm) {
        edge_count = 1;
        puts("alternate_unavailable 0 0");
    }
    int fd = xdp_input_capture_session_connect_to_eis(session, &error);
    if (fd < 0)
        fail("cannot connect to portal EIS");
    receiver = ei_new_receiver(NULL);
    if (!receiver || ei_setup_backend_fd(receiver, fd) != 0)
        fail("EIS setup failed");
    g_unix_fd_add(ei_get_fd(receiver), G_IO_IN | G_IO_ERR | G_IO_HUP, dispatch_ei, NULL);
    configure_barrier();
}

static void session_ready(void) {
    if (report_permission)
        puts("permission_finished 0 0");
    if (!session)
        fail("input capture permission denied or unavailable");
    GList *zones = xdp_input_capture_session_get_zones(session);
    if (!zones || (zones->next && (!allow_dual || zones->next->next)))
        fail("unsupported number of active displays");
    for (guint i = 0; zones; zones = zones->next, i++) {
        monitor_region *zone = &monitor_zones[i];
        g_object_get(zones->data, "width", &zone->width, "height", &zone->height, "x", &zone->x, "y", &zone->y, NULL);
        if (!monitor_region_valid(zone))
            fail("unsupported display geometry");
    }
    g_signal_connect(session, "activated", G_CALLBACK(activated), NULL);
    g_signal_connect(session, "deactivated", G_CALLBACK(deactivated), NULL);
    g_signal_connect_swapped(session, "disabled", G_CALLBACK(disabled), NULL);
    g_signal_connect_swapped(session, "zones-changed", G_CALLBACK(zones_changed), NULL);
    g_signal_connect_swapped(xdp_input_capture_session_get_session(session), "closed",
                             G_CALLBACK(invalidated), NULL);
    if (monitor_zones[1].width != 0) {
        if (edge_count == 2) {
            edge_count = 1; // The preview owns one exposed edge only.
            puts("alternate_unavailable 0 0");
        }
        awaiting_monitor_selection = TRUE;
        for (guint i = 0; i < 2; i++) {
            printf("zone_origin %d %d\n", monitor_zones[i].x, monitor_zones[i].y);
            printf("zone_extent %u %u\n", monitor_zones[i].width, monitor_zones[i].height);
        }
        return;
    }
    prepare_zone(&monitor_zones[0]);
}
static void capture_v1_ready(GObject *source, GAsyncResult *result, gpointer unused) {
    session = xdp_portal_create_input_capture_session_finish(XDP_PORTAL(source), result, NULL);
    session_ready();
}

static void capture_v2_started(GObject *source, GAsyncResult *result, gpointer unused) {
    if (!capture_v2.start_finish(session, result, NULL))
        fail("input capture permission denied or unavailable");
    save_restore_token(token_directory, token_name, capture_v2.get_token(session));
    if (token_directory >= 0) {
        close(token_directory);
        token_directory = -1;
    }
    session_ready();
}

static void capture_v2_created(GObject *source, GAsyncResult *result, gpointer unused) {
    session = capture_v2.create_finish(XDP_PORTAL(source), result, NULL);
    if (!session)
        fail("cannot create input capture session");
    g_autofree char *previous = load_restore_token(token_directory, token_name);
    if (token_directory >= 0)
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

static gboolean parse_edge(struct edge_config *edge, char **args, gboolean span, gboolean allow_full) {
    if (strcmp(args[0], "LEFT") && strcmp(args[0], "RIGHT") && strcmp(args[0], "TOP") && strcmp(args[0], "BOTTOM"))
        return FALSE;
    char *end = NULL;
    long inset = strtol(args[1], &end, 10);
    if (!end || *end || inset < 1 || inset > 32766)
        return FALSE;
    edge->rearm = (int)inset;
    edge->vertical = strcmp(args[0], "TOP") == 0 || strcmp(args[0], "BOTTOM") == 0;
    edge->high = strcmp(args[0], "RIGHT") == 0 || strcmp(args[0], "BOTTOM") == 0;
    if (!span || (allow_full && strcmp(args[2], "0") == 0 && strcmp(args[3], "0") == 0))
        return TRUE;
    const long first = strtol(args[2], &end, 10);
    if (end == args[2] || *end || first < 2 || first > 93)
        return FALSE;
    const long last = strtol(args[3], &end, 10);
    if (end == args[3] || *end || last < first + 5 || last > 98)
        return FALSE;
    edge->band_start = (int)first;
    edge->band_end = (int)last;
    return TRUE;
}

static gboolean report_progress(gpointer unused) {
    if (enabled)
        puts("alive 0 0");
    return G_SOURCE_CONTINUE;
}

int main(int argc, char **argv) {
    if (argc > 1 && strcmp(argv[argc - 1], "--dual-monitor") == 0) {
        allow_dual = TRUE;
        argc--;
    }
    if ((argc != 3 && argc != 5 && argc != 9) ||
        !parse_edge(&edges[0], &argv[1], argc >= 5, argc == 9))
        return 2;
    if (argc == 9) {
        if (!parse_edge(&edges[1], &argv[5], TRUE, TRUE) || strcmp(argv[1], argv[5]) == 0)
            return 2;
        edge_count = 2;
    }
    setvbuf(stdout, NULL, _IOLBF, 0);
    report_health = g_strcmp0(g_getenv("KRASIS_WAYLAND_HEALTH"), "1") == 0;
    if (report_health)
        g_timeout_add(500, report_progress, NULL);
    GSettingsSchemaSource *source = g_settings_schema_source_get_default();
    if (source) {
        GSettingsSchema *schema = g_settings_schema_source_lookup(source, "org.gnome.desktop.peripherals.keyboard", TRUE);
        if (schema) {
            keyboard_settings = g_settings_new_full(schema, NULL, NULL);
            g_settings_schema_unref(schema);
        }
    }
    GIOChannel *in = g_io_channel_unix_new(0);
    g_io_add_watch(in, G_IO_IN | G_IO_HUP | G_IO_ERR, command, NULL);
    XdpPortal *portal = xdp_portal_new();
    report_permission = g_strcmp0(g_getenv("KRASIS_WAYLAND_REPORT_PERMISSION"), "1") == 0;
    if (supports_capture_v2(portal)) {
        token_directory = open_restore_directory();
        capture_v2.create(portal, NULL, capture_v2_created, NULL);
    } else {
        if (report_permission)
            puts("permission_pending 0 0");
        xdp_portal_create_input_capture_session(portal, NULL, capture_devices, NULL, capture_v1_ready, NULL);
    }
    g_main_loop_run(g_main_loop_new(NULL, FALSE));
    return 0;
}
