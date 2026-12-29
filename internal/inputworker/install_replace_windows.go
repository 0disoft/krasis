//go:build windows

package inputworker

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func (files *installFiles) replace(ctx context.Context, target installImages) error {
	if err := files.check(ctx); err != nil {
		return err
	}
	if !missingInstallPath(files.directory(installRetired)) {
		return ErrAuthority
	}
	hasTarget := target.valid()
	if !hasTarget && target != (installImages{}) {
		return ErrAuthority
	}
	hasActive := !missingInstallPath(files.directory(installActive))
	check := func(kind installDirectory, expected *installImages) error {
		images, err := files.readImages(ctx, kind, expected)
		if err != nil {
			return err
		}
		if images.Close() != nil {
			return ErrAuthority
		}
		return nil
	}
	candidate := func() error { return check(installCandidate, &target) }
	active := func() error { return check(installActive, nil) }
	if err := verifyInstallReplacement(ctx, hasTarget, hasActive, candidate, active); err != nil {
		return err
	}
	if hasActive {
		if err := moveInstallPathOperation(files.directory(installActive), files.directory(installRetired), false, "directory_retire_move"); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ErrAuthority
	}
	if hasTarget {
		return moveInstallPathOperation(files.directory(installCandidate), files.directory(installActive), false, "directory_activate_move")
	}
	return nil
}

func (files *installFiles) restore(ctx context.Context, previous installSnapshot) error {
	if err := files.check(ctx); err != nil || !previous.valid() {
		return ErrAuthority
	}
	// If replacement failed because a running agent pinned its old image, that
	// installation is still intact. Do not delete it just to copy it back.
	if previous.Present {
		if current, err := files.readImages(ctx, installActive, &previous.Images); err == nil {
			return current.Close()
		}
		backup, err := files.readImages(ctx, installBackup, &previous.Images)
		if err != nil {
			return err
		}
		if backup.Close() != nil {
			return ErrAuthority
		}
	}
	if err := files.removeDirectory(ctx, installActive); err != nil {
		return err
	}
	if previous.Present {
		return moveInstallPathOperation(files.directory(installBackup), files.directory(installActive), false, "directory_restore_move")
	}
	return nil
}

// No recursive deletion and no request paths. Unexpected names, subdirectories,
// reparse points and unprotected files leave the recovery journal intact.
func (files *installFiles) removeDirectory(ctx context.Context, kind installDirectory) error {
	if err := files.check(ctx); err != nil {
		return err
	}
	directory := files.directory(kind)
	if missingInstallPath(directory) {
		return nil
	}
	pinned, err := openProtected(directory, true)
	if err != nil {
		return err
	}
	defer pinned.Close()
	reader, err := os.Open(directory)
	if err != nil {
		return installNativeError("file_open", ErrAuthority, err)
	}
	entries, readErr := reader.ReadDir(len(installFileNames) + 1)
	_ = reader.Close()
	if readErr != nil && readErr != io.EOF || len(entries) > len(installFileNames) {
		return ErrAuthority
	}
	for _, entry := range entries {
		allowed := false
		for _, name := range installFileNames {
			allowed = allowed || entry.Name() == name
		}
		if !allowed || entry.IsDir() || entry.Type()&os.ModeType != 0 {
			return ErrAuthority
		}
		// Validate the entire list before removing its first member.
		file, err := openProtected(filepath.Join(directory, entry.Name()), false)
		if err != nil {
			return err
		}
		_ = file.Close()
	}
	for _, entry := range entries {
		if err := removeInstallFile(ctx, filepath.Join(directory, entry.Name())); err != nil {
			return err
		}
	}
	if ctx.Err() != nil || pinned.Close() != nil {
		return ErrAuthority
	}
	name, err := windows.UTF16PtrFromString(directory)
	if err != nil {
		return ErrAuthority
	}
	if err := windows.RemoveDirectory(name); err != nil {
		return installNativeError("directory_remove", ErrAuthority, err)
	}
	return nil
}

func removeInstallFile(ctx context.Context, path string) error {
	if ctx.Err() != nil {
		return ErrAuthority
	}
	if missingInstallPath(path) {
		return nil
	}
	file, err := openProtected(path, false)
	if err != nil {
		return err
	}
	if file.Close() != nil {
		return ErrAuthority
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ErrAuthority
	}
	if err := windows.DeleteFile(name); err != nil {
		return installNativeError("file_delete", ErrAuthority, err)
	}
	return nil
}

func (files *installFiles) finish(ctx context.Context) error {
	if err := files.check(ctx); err != nil {
		return err
	}
	for _, kind := range []installDirectory{installCandidate, installBackup, installRetired} {
		if err := files.removeDirectory(ctx, kind); err != nil {
			return err
		}
	}
	for _, name := range []string{"INPUT-TRANSACTION.pending", "INPUT-TRANSACTION.json"} {
		if err := removeInstallFile(ctx, filepath.Join(files.root, name)); err != nil {
			return err
		}
	}
	return nil
}
