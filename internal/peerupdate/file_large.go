package peerupdate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
)

// File protocol features are nested. A newer generation alone cannot
// authorize resume, manifest or large transfers without the earlier layers.
type fileSupport struct{ resume, batch, large bool }

func (m *Manager) fileSupport(c PeerCapabilities) fileSupport {
	c.limitFiles(m.generation)
	return fileSupport{resume: c.DeviceFileResume, batch: c.DeviceFileBatch, large: c.DeviceFileLarge}
}

func (m *Manager) largeFiles(c PeerCapabilities) bool {
	return m.fileSupport(c).large
}

func (m *Manager) LargeFiles(peer string) bool {
	return m.largeFiles(m.InspectWorkspace(peer, time.Now()).Capabilities)
}
func (o FileOffer) extended() bool { return o.Bytes > LegacyFileBytes || o.Folder != "" }
func (o FileOffer) lifetime() time.Duration {
	if o.extended() {
		return 24 * time.Hour
	}
	return fileResumeLifetime
}
func (q fileQueue) extended() bool {
	if len(q.Items) > LegacyQueuedFiles {
		return true
	}
	for _, v := range q.Items {
		if v.Bytes > LegacyFileBytes || v.Folder != "" {
			return true
		}
	}
	return false
}
func (m fileManifest) extended() bool {
	if len(m.Files) > LegacyQueuedFiles {
		return true
	}
	for _, v := range m.Files {
		if v.extended() {
			return true
		}
	}
	return false
}

// The route determines batch mode; decoded frames do not carry that local flag.
func (m *Manager) supportsFileFrame(peer string, batch bool, frame fileFrame) bool {
	return !frame.extended() || (batch && m.LargeFiles(peer))
}

func (fr fileFrame) extended() bool {
	return fr.Offer != nil && fr.Offer.extended() || fr.Batch != nil && fr.Batch.extended() ||
		fr.Receipt != nil && fr.Receipt.Offset != nil && *fr.Receipt.Offset > LegacyFileBytes
}

func validFolderName(folder, name string) bool {
	if folder == "" {
		return true
	}
	parts := strings.Split(folder, "/")
	if len(parts) > 16 || !validClipboardFilePath(folder+"/"+name) {
		return false
	}
	for _, part := range parts {
		if !validDeviceFileName(part) {
			return false
		}
	}
	return true
}

func relativeFolder(root, path string) (string, bool) {
	if root == "" {
		return "", true
	}
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return "", false
	}
	sub, err := filepath.Rel(root, filepath.Dir(path))
	if err != nil || !filepath.IsLocal(sub) {
		return "", false
	}
	folder := filepath.ToSlash(filepath.Join(filepath.Base(root), sub))
	return folder, validFolderName(folder, filepath.Base(path))
}

func (q fileQueue) tree() []FileOffer {
	var files []FileOffer
	for _, item := range q.Items {
		files = append(files, FileOffer{Folder: item.Folder, Name: item.Name})
	}
	return files
}

// New selections must also be unambiguous under uppercase comparison
// (e.g. σ and ς). Keep existing queues and wire manifests readable.
func validSelectionTree(files []FileOffer) bool {
	return validTree(files) && validTreeBy(files, strings.ToUpper)
}

func validTree(files []FileOffer) bool {
	return validTreeBy(files, strings.ToLower)
}

func validTreeBy(files []FileOffer, keyFor func(string) string) bool {
	if len(files) == 0 {
		return false
	}
	root, _, _ := strings.Cut(files[0].Folder, "/")
	used := map[string]string{}
	for _, file := range files {
		name, _, _ := strings.Cut(file.Folder, "/")
		if name != root || !validFolderName(file.Folder, file.Name) {
			return false
		}
		if root == "" {
			continue
		}
		var dir string
		for _, part := range strings.Split(file.Folder, "/") {
			dir += part + "/"
			key := keyFor(strings.TrimSuffix(dir, "/"))
			if prev, ok := used[key]; ok && prev != dir {
				return false
			}
			used[key] = dir
		}
		key := keyFor(dir + file.Name)
		if _, ok := used[key]; ok {
			return false
		}
		used[key] = "file"
	}
	return true
}

func (b receiveFileBatch) destination(o FileOffer) string {
	if o.Folder == "" {
		return b.Directory
	}
	_, sub, _ := strings.Cut(o.Folder, "/")
	return filepath.Join(b.Directory, b.Root, filepath.FromSlash(sub))
}

func validReceivedPath(path, folder string) bool {
	if len(path) > 8192 || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return false
	}
	if folder != "" {
		parts := strings.Split(folder, "/")
		for i := len(parts) - 1; i >= 0; i-- {
			name := filepath.Base(path)
			if !validDeviceFileName(name) || i > 0 && name != parts[i] {
				return false
			}
			path = filepath.Dir(path)
		}
	}
	return filepath.Base(path) == receivedDirectory
}

// Only paths recorded by the local history are eligible for opening.
func ReceivedPath(path string) bool {
	if len(path) > 8192 || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return false
	}
	for depth := 0; depth <= 16; depth++ {
		if filepath.Base(path) == receivedDirectory {
			return true
		}
		if !validDeviceFileName(filepath.Base(path)) {
			return false
		}
		path = filepath.Dir(path)
	}
	return false
}

func (b *receiveFileBatch) prepareDestination(dir *securefs.Directory, copyFolder bool) (*securefs.Directory, string) {
	var total int64
	for _, file := range b.Manifest.Files {
		total += file.Bytes
	}
	if b.Manifest.extended() && !hasFileSpace(dir.Handle(), total) {
		return nil, "disk_space"
	}
	first := b.Manifest.Files[0]
	if first.Folder == "" {
		if copyFolder {
			return nil, "invalid_request"
		}
		return nil, "ok"
	}
	root, _, _ := strings.Cut(first.Folder, "/")
	if copyFolder {
		root = "Krasis-" + b.ReviewID[:12]
	}
	child, err := dir.CreateDirectory(root, 0700)
	if errors.Is(err, os.ErrExist) {
		return nil, "folder_exists"
	}
	if err != nil {
		return nil, "unsafe_folder"
	}
	if peercredentials.ProtectSecurityDirectoryHandle(child.Handle()) != nil {
		_ = child.RemoveSelf()
		child.Close()
		return nil, "unsafe_folder"
	}
	b.Root = root
	return child, "ok"
}
func (b receiveFileBatch) openDestination(o FileOffer) (*securefs.Directory, error) {
	if o.Folder == "" {
		return openPrivateReceived(b.Directory)
	}
	path := filepath.Join(b.Directory, b.Root)
	dir, err := openPrivateReceived(path)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(o.Folder, "/")[1:] {
		path = filepath.Join(path, part)
		next, e := dir.CreateDirectory(part, 0700)
		dir.Close()
		if errors.Is(e, os.ErrExist) {
			next, e = openPrivateReceived(path)
		} else if e == nil {
			e = peercredentials.ProtectSecurityDirectoryHandle(next.Handle())
		}
		if e != nil {
			if next != nil {
				next.Close()
			}
			return nil, e
		}
		dir = next
	}
	return dir, nil
}
