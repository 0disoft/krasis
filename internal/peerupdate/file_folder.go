package peerupdate

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/0disoft/krasis/internal/securefs"
)

// Paths and source identities remain native. Only the relative file list and
// a one-use review token are exposed to the desktop renderer.
type FolderSelection struct {
	Code    string       `json:"code"`
	ID      string       `json:"id,omitempty"`
	Files   []QueuedFile `json:"files,omitempty"`
	Bytes   int64        `json:"bytes,omitempty"`
	root    string
	paths   []string
	sources []queuedFileSource
}

func (s FolderSelection) Confirm() (string, []string, bool) {
	if s.Code != "ok" || len(s.paths) == 0 {
		return "", nil, false
	}
	for i, path := range s.paths {
		src, size, code := inspectQueuedSource(path)
		if code != "ok" || size != s.Files[i].Bytes || *src != s.sources[i] {
			return "", nil, false
		}
	}
	return s.root, s.paths, true
}

func PreviewFolder(root string, retry *FileQueueView) FolderSelection {
	root = filepath.Clean(root)
	fail := func(code string) FolderSelection { return FolderSelection{Code: code} }
	if !filepath.IsAbs(root) || !validDeviceFileName(filepath.Base(root)) {
		return fail("invalid_file")
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return fail("unavailable")
	}
	s := FolderSelection{Code: "ok", ID: hex.EncodeToString(token[:]), root: root}
	add := func(path string) string {
		folder, ok := relativeFolder(root, path)
		if !ok || !ValidQueuedFilePath(path) {
			return "invalid_file"
		}
		if len(s.paths) >= MaxQueuedFiles {
			return "queue_full"
		}
		src, size, code := inspectQueuedSource(path)
		if code != "ok" {
			return code
		}
		s.Files = append(s.Files, QueuedFile{Folder: folder, Name: filepath.Base(path), Bytes: size})
		s.Bytes += size
		s.paths = append(s.paths, path)
		s.sources = append(s.sources, *src)
		return "ok"
	}
	if retry != nil {
		for _, v := range retry.Items {
			if (v.State == fileFailed || v.State == fileExpired) && v.Folder != "" {
				path := filepath.Join(filepath.Dir(root), filepath.FromSlash(v.Folder), v.Name)
				if code := add(path); code != "ok" {
					return fail(code)
				}
			}
		}
	} else {
		budget := 512
		var visit func(string, int) string
		visit = func(path string, depth int) string {
			if depth > 16 {
				return "invalid_file"
			}
			// Validate each directory before reading a bounded number of entries.
			dir, err := securefs.OpenReadDirectory(path)
			if err != nil {
				return "invalid_file"
			}
			defer dir.Close()
			d, err := os.Open(path)
			if err != nil {
				return "invalid_file"
			}
			entries, err := d.ReadDir(budget + 1)
			d.Close()
			if err != nil && err != io.EOF {
				return "invalid_file"
			}
			budget -= len(entries)
			if budget < 0 {
				return "queue_full"
			}
			sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
			for _, entry := range entries {
				if !validDeviceFileName(entry.Name()) || entry.Type()&os.ModeSymlink != 0 {
					return "invalid_file"
				}
				child := filepath.Join(path, entry.Name())
				var code string
				if entry.IsDir() {
					code = visit(child, depth+1)
				} else if entry.Type().IsRegular() {
					code = add(child)
				} else {
					return "invalid_file"
				}
				if code != "ok" {
					return code
				}
			}
			return "ok"
		}
		if code := visit(root, 1); code != "ok" {
			return fail(code)
		}
	}
	// Apply the same path rules as queue admission before issuing a review token.
	tree := make([]FileOffer, len(s.Files))
	for i, f := range s.Files {
		tree[i] = FileOffer{Folder: f.Folder, Name: f.Name}
	}
	if !validSelectionTree(tree) {
		return fail("invalid_file")
	}
	return s
}
