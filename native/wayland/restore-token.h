/* Wayland restore tokens are opaque portal credentials scoped to the desktop
 * application and capability. Keep them out of stdout and diagnostics. */
#pragma once

#include <fcntl.h>
#include <glib.h>
#include <linux/openat2.h>
#include <stdio.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <unistd.h>

static int open_restore_directory(void) {
    const char *data = g_get_user_data_dir();
    if (!g_path_is_absolute(data))
        return -1;
    g_autofree char *root = g_build_filename(data, "Krasis", NULL);
    const struct open_how how = {
        .flags = O_RDONLY | O_DIRECTORY | O_CLOEXEC,
        .resolve = RESOLVE_NO_SYMLINKS | RESOLVE_NO_MAGICLINKS,
    };
    int directory = (int)syscall(SYS_openat2, AT_FDCWD, root, &how, sizeof(how));
    if (directory < 0)
        return -1;
    struct stat info;
    if (fstat(directory, &info) != 0 || info.st_uid != geteuid() || (info.st_mode & 077)) {
        close(directory);
        return -1;
    }
    return directory;
}

static char *load_restore_token(int directory, const char *name) {
    if (directory < 0)
        return NULL;
    int fd = openat(directory, name, O_RDONLY | O_CLOEXEC | O_NOFOLLOW | O_NONBLOCK);
    if (fd < 0)
        return NULL;
    struct stat info;
    char token[37] = {0};
    gboolean valid = fstat(fd, &info) == 0 && S_ISREG(info.st_mode) &&
        info.st_uid == geteuid() && info.st_nlink == 1 && !(info.st_mode & 077) &&
        info.st_size == 36 &&
        read(fd, token, sizeof(token)) == 36 && g_uuid_string_is_valid(token);
    close(fd);
    return valid ? g_strdup(token) : NULL;
}

static void save_restore_token(int directory, const char *name, const char *token) {
    if (directory < 0)
        return;
    if (!token || !g_uuid_string_is_valid(token)) {
        if (unlinkat(directory, name, 0) == 0)
            fsync(directory);
        return;
    }
    g_autofree char *id = g_uuid_string_random();
    g_autofree char *temporary = g_strconcat(".restore-", id, NULL);
    int fd = openat(directory, temporary, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0600);
    if (fd >= 0) {
        gboolean written = fchmod(fd, 0600) == 0 && write(fd, token, 36) == 36 && fsync(fd) == 0;
        if (close(fd) == 0 && written && renameat(directory, temporary, directory, name) == 0) {
            if (fsync(directory) == 0)
                return;
        } else {
            unlinkat(directory, temporary, 0);
        }
    }
    fprintf(stderr, "Krasis Wayland: could not save portal permission\n");
}
