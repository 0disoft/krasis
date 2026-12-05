/* Wayland restore tokens are opaque portal credentials scoped to the desktop
 * application and capability. Keep them out of stdout and diagnostics. */
#pragma once

#include <fcntl.h>
#include <glib/gstdio.h>
#include <sys/stat.h>
#include <unistd.h>

static char *restore_path(const char *name) {
    const char *data = g_get_user_data_dir();
    if (!g_path_is_absolute(data))
        return NULL;
    g_autofree char *root = g_build_filename(data, "Krasis", NULL);
    struct stat info;
    if (g_lstat(root, &info) != 0 || !S_ISDIR(info.st_mode) ||
        info.st_uid != getuid() || (info.st_mode & 077))
        return NULL;
    return g_build_filename(root, name, NULL);
}

static char *load_restore_token(const char *path) {
    if (!path)
        return NULL;
    int fd = g_open(path, O_RDONLY | O_CLOEXEC | O_NOFOLLOW | O_NONBLOCK, 0);
    if (fd < 0)
        return NULL;
    struct stat info;
    char token[37] = {0};
    gboolean valid = fstat(fd, &info) == 0 && S_ISREG(info.st_mode) &&
        info.st_uid == getuid() && !(info.st_mode & 077) && info.st_size == 36 &&
        read(fd, token, sizeof(token)) == 36 && g_uuid_string_is_valid(token);
    close(fd);
    return valid ? g_strdup(token) : NULL;
}

static void save_restore_token(const char *path, const char *token) {
    if (!path)
        return;
    if (!token || !g_uuid_string_is_valid(token)) {
        g_unlink(path);
        return;
    }
    if (!g_file_set_contents_full(path, token, 36,
            G_FILE_SET_CONTENTS_CONSISTENT | G_FILE_SET_CONTENTS_DURABLE, 0600, NULL))
        fprintf(stderr, "Krasis Wayland: could not save portal permission\n");
}
