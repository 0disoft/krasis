#define main krasis_pointer_main
#include "pointer.c"
#undef main

static void dispatch_repeat(guint id) {
    g_assert_cmpuint(id, >, 0);
    GSource *source = g_main_context_find_source_by_id(NULL, id);
    g_assert_nonnull(source);
    g_source_set_ready_time(source, 0);
    g_assert_true(g_main_context_iteration(NULL, FALSE));
}

static void held_arrow_through_modifiers(void) {
    if (g_test_subprocess()) {
        keyboard_settings = g_settings_new("org.gnome.desktop.peripherals.keyboard");
        granted = TRUE;
        activation = keyboard_sequence = 1;
        printf("Krasis input events\n");

        capture_key(KEY_RIGHT, TRUE);
        const guint initial = repeat_timer;
        capture_key(KEY_LEFTSHIFT, TRUE);
        g_assert_cmpuint(repeat_timer, ==, initial);
        dispatch_repeat(initial);

        const guint interval = repeat_timer;
        capture_key(KEY_RIGHTCTRL, TRUE);
        dispatch_repeat(interval);
        capture_key(KEY_LEFTSHIFT, FALSE);
        capture_key(KEY_RIGHTCTRL, FALSE);
        g_assert_cmpuint(repeat_timer, ==, interval);
        dispatch_repeat(interval);

        capture_key(KEY_RIGHT, FALSE);
        g_assert_cmpuint(repeat_timer, ==, 0);
        g_assert_null(g_main_context_find_source_by_id(NULL, interval));
        g_main_context_iteration(NULL, FALSE);
        g_assert_cmpuint(held_keys, ==, 0);
        g_clear_object(&keyboard_settings);
        return;
    }

    g_test_trap_subprocess(NULL, 5 * G_USEC_PER_SEC, 0);
    g_test_trap_assert_passed();
    g_autofree char *expected = g_strdup_printf(
        "*Krasis input events\n"
        "key %u 1\nkey %u 1\nkey %u 1\n"
        "key %u 1\nkey %u 1\n"
        "key %u 0\nkey %u 0\nkey %u 1\nkey %u 0\n",
        KEY_RIGHT, KEY_LEFTSHIFT, KEY_RIGHT,
        KEY_RIGHTCTRL, KEY_RIGHT,
        KEY_LEFTSHIFT, KEY_RIGHTCTRL, KEY_RIGHT, KEY_RIGHT);
    g_test_trap_assert_stdout(expected);
}

static void health_only_while_enabled(void) {
    if (g_test_subprocess()) {
        puts("begin");
        guint timer = g_timeout_add(500, report_progress, NULL);
        dispatch_repeat(timer);
        enabled = TRUE;
        dispatch_repeat(timer);
        enabled = FALSE;
        dispatch_repeat(timer);
        g_source_remove(timer);
        puts("end");
        return;
    }
    g_test_trap_subprocess(NULL, 5 * G_USEC_PER_SEC, 0);
    g_test_trap_assert_passed();
    g_test_trap_assert_stdout("*begin\nalive 0 0\nend\n");
}

int main(int argc, char **argv) {
    g_test_init(&argc, &argv, NULL);
    g_test_add_func("/wayland/repeat/held-arrow-through-modifiers", held_arrow_through_modifiers);
    g_test_add_func("/wayland/health/enabled-only", health_only_while_enabled);
    return g_test_run();
}
