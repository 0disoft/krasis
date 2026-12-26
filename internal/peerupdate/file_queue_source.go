package peerupdate

import (
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/0disoft/krasis/internal/securefs"
)

const MaxQueuedFilePath = 4096

type queuedFileSource struct {
	Path     string    `json:"path"`
	Volume   uint64    `json:"volume"`
	Index    uint64    `json:"index"`
	Modified time.Time `json:"modified"`
}

func ValidQueuedFilePath(path string) bool {
	return len(path) <= MaxQueuedFilePath && utf8.ValidString(path) && filepath.IsAbs(path) && filepath.Clean(path) == path &&
		strings.IndexFunc(path, unicode.IsControl) < 0 && validDeviceFileName(filepath.Base(path))
}

func openDeviceFile(path string) (*os.File, os.FileInfo, string) {
	dir, err := securefs.OpenReadDirectory(filepath.Dir(path))
	if err != nil {
		return nil, nil, "invalid_file"
	}
	defer dir.Close()
	file, err := dir.Open(filepath.Base(path))
	if err != nil {
		return nil, nil, "invalid_file"
	}
	info, err := file.Stat()
	switch {
	case err != nil || !info.Mode().IsRegular():
		_ = file.Close()
		return nil, nil, "invalid_file"
	case info.Size() > MaxDeviceFileBytes:
		_ = file.Close()
		return nil, nil, "file_too_large"
	}
	return file, info, "ok"
}

func inspectQueuedSource(path string) (*queuedFileSource, int64, string) {
	file, info, code := openDeviceFile(path)
	if code != "ok" {
		return nil, 0, code
	}
	defer file.Close()
	volume, index := queuedFileIdentity(file, info)
	if index == 0 || info.ModTime().IsZero() {
		return nil, 0, "invalid_file"
	}
	return &queuedFileSource{Path: path, Volume: volume, Index: index, Modified: info.ModTime()}, info.Size(), "ok"
}

func (s queuedFileSource) matches(file *os.File, info os.FileInfo, size int64) bool {
	volume, index := queuedFileIdentity(file, info)
	return index != 0 && s.Index == index && s.Volume == volume && s.Modified.Equal(info.ModTime()) && size == info.Size()
}
