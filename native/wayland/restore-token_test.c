#define _GNU_SOURCE
#include "restore-token.h"

int main(void) {
    g_autoptr(GError) error = NULL;
    g_autofree char *data = g_dir_make_tmp("krasis-restore-test-XXXXXX", &error);
    g_assert_no_error(error);
    g_assert_nonnull(data);
    g_assert_true(g_setenv("XDG_DATA_HOME", data, TRUE));

    g_autofree char *root = g_build_filename(data, "Krasis", NULL);
    g_assert_cmpint(mkdir(root, 0700), ==, 0);
    int directory = open_restore_directory();
    g_assert_cmpint(directory, >=, 0);
    const char name[] = "fixture.restore";
    g_assert_null(load_restore_token(directory, name));

    g_autofree char *token = g_uuid_string_random();
    save_restore_token(directory, name, token);
    g_autofree char *loaded = load_restore_token(directory, name);
    g_assert_cmpstr(loaded, ==, token);
    struct stat info;
    g_assert_cmpint(fstatat(directory, name, &info, AT_SYMLINK_NOFOLLOW), ==, 0);
    g_assert_cmpuint(info.st_mode & 0777, ==, 0600);

    g_assert_cmpint(linkat(directory, name, directory, "copy", 0), ==, 0);
    g_assert_null(load_restore_token(directory, name));
    g_assert_cmpint(unlinkat(directory, "copy", 0), ==, 0);
    g_assert_cmpint(fchmodat(directory, name, 0644, 0), ==, 0);
    g_assert_null(load_restore_token(directory, name));

    g_autofree char *replacement = g_uuid_string_random();
    save_restore_token(directory, name, replacement);
    g_autofree char *reloaded = load_restore_token(directory, name);
    g_assert_cmpstr(reloaded, ==, replacement);
    g_assert_cmpint(fstatat(directory, name, &info, AT_SYMLINK_NOFOLLOW), ==, 0);
    g_assert_cmpuint(info.st_mode & 0777, ==, 0600);
    save_restore_token(directory, name, NULL);
    g_assert_null(load_restore_token(directory, name));
    g_assert_cmpint(symlinkat("missing", directory, name), ==, 0);
    g_assert_null(load_restore_token(directory, name));
    g_assert_cmpint(unlinkat(directory, name, 0), ==, 0);
    g_assert_cmpint(close(directory), ==, 0);

    g_assert_cmpint(chmod(root, 0755), ==, 0);
    g_assert_cmpint(open_restore_directory(), ==, -1);
    g_assert_cmpint(rmdir(root), ==, 0);
    g_assert_cmpint(symlink(data, root), ==, 0);
    g_assert_cmpint(open_restore_directory(), ==, -1);
    g_assert_cmpint(unlink(root), ==, 0);
    g_assert_cmpint(rmdir(data), ==, 0);
    return 0;
}
