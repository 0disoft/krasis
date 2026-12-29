//go:build linux || windows

// Package clipboardshelf stores manually saved clipboard items for the current user.
package clipboardshelf

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/0disoft/krasis/internal/clipboardshelf/payload"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
)

const (
	fileName   = "clipboard-shelf.json"
	maxItems   = 100
	maxText    = payload.MaxTextBytes
	maxPayload = 16 << 20
	maxFile    = 24 << 20
)

var (
	ErrInvalid = errors.New("invalid shelf item")
	ErrFull    = errors.New("clipboard shelf is full")
)

type Draft struct {
	Title string `json:"title"`
	Text  string `json:"text,omitempty"`
	PNG   []byte `json:"png,omitempty"`
}

type item struct {
	ID string `json:"id"`
	Draft
}

type Summary struct {
	Expires  int64    `json:"expires,omitempty"`
	Folder   string   `json:"folder,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Category string   `json:"category,omitempty"`
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Kind     string   `json:"kind"`
	Preview  string   `json:"preview"`
	Favorite bool     `json:"favorite,omitempty"`
}

type document struct {
	Version int    `json:"version"`
	Items   []item `json:"items"`
}

// Only the single-instance desktop workspace owns this store.
var gate sync.Mutex

func Add(base string, draft Draft) error {
	draft.Title = strings.TrimSpace(draft.Title)
	if err := validate(draft, payload.ValidPNG); err != nil {
		return err
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	return withDocument(base, func(dir *securefs.Directory, doc *document) error {
		doc.Items = slices.Insert(doc.Items, 0, item{ID: hex.EncodeToString(id[:]), Draft: draft})
		if len(doc.Items) > maxItems || payloadSize(doc.Items) > maxPayload {
			return ErrFull
		}
		return write(base, dir, doc)
	})
}

func Read(base, id string) (Draft, error) {
	var draft Draft
	err := withShelf(base, func(dir *securefs.Directory) error {
		file, info, err := openDocument(dir)
		if err != nil {
			return err
		}
		if file == nil {
			return os.ErrNotExist
		}
		defer file.Close()
		// Only text is indexed. Read PNGs and cold selections from this same handle.
		if searchCache.base == base && sameShelfFile(searchCache.file, info) {
			for _, entry := range searchCache.entries {
				if entry.summary.ID == id && entry.summary.Kind == "text" {
					draft = Draft{Title: entry.summary.Title, Text: entry.originalText}
					return nil
				}
			}
		}
		doc, err := decodeDocument(file)
		if err != nil {
			return err
		}
		for _, item := range doc.Items {
			if item.ID == id {
				draft = item.Draft
				return nil
			}
		}
		return os.ErrNotExist
	})
	return draft, err
}

func Delete(base, id string) error {
	return withDocument(base, func(dir *securefs.Directory, doc *document) error {
		index := slices.IndexFunc(doc.Items, func(item item) bool { return item.ID == id })
		if index < 0 {
			return os.ErrNotExist
		}
		return deleteWithLabels(dir, id, func() error {
			doc.Items = slices.Delete(doc.Items, index, index+1)
			if len(doc.Items) == 0 {
				if err := dir.Remove(fileName); err != nil {
					return err
				}
				searchCache = shelfSearchCache{}
				return nil
			}
			return write(base, dir, doc)
		})
	})
}

func deleteWithLabels(dir *securefs.Directory, id string, commit func() error) error {
	return deleteManyWithLabels(dir, map[string]bool{id: true}, commit)
}

func deleteManyWithLabels(dir *securefs.Directory, ids map[string]bool, commit func() error) error {
	// A missing or unreadable sidecar must not block content removal.
	labels, err := readLabels(dir)
	changed := false
	for id := range ids {
		if _, ok := labels[id]; ok {
			changed = true
			break
		}
	}
	if err != nil || !changed {
		return commit()
	}

	doc := labelDocument{Version: 1, Entries: labels}
	prior, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return commitWithSidecar(dir, labelsFile, prior, func() error {
		for id := range ids {
			delete(labels, id)
		}
		return writeLabels(dir, doc)
	}, commit)
}

// The caller holds gate. Reserve the backup before changing either file:
// a failed primary write may leave no space to recreate the sidecar.
func commitWithSidecar(dir *securefs.Directory, name string, prior []byte, updateSidecar, commit func() error) error {
	backup, err := stagePrivate(dir, writeBytes(prior), nil)
	if err != nil {
		return err
	}
	defer dir.Remove(backup)
	if err := updateSidecar(); err != nil {
		return err
	}
	if err := commit(); err != nil {
		return errors.Join(err, dir.Replace(backup, name))
	}
	return nil
}

func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	var raw [16]byte
	_, err := hex.Decode(raw[:], []byte(id))
	return err == nil
}

func ValidateText(text string) error {
	if !payload.ValidText(text) {
		return ErrInvalid
	}
	return nil
}

func validate(draft Draft, validPNG func([]byte) bool) error {
	if !utf8.ValidString(draft.Title) || utf8.RuneCountInString(draft.Title) > 80 ||
		strings.ContainsAny(draft.Title, "\x00\r\n") {
		return ErrInvalid
	}
	if len(draft.PNG) == 0 {
		return ValidateText(draft.Text)
	}
	if draft.Text != "" || !validPNG(draft.PNG) {
		return ErrInvalid
	}
	return nil
}

func payloadSize(items []item) int {
	total := 0
	for _, item := range items {
		total += len(item.Text) + len(item.PNG)
	}
	return total
}

func withDocument(base string, use func(*securefs.Directory, *document) error) error {
	return withShelf(base, func(dir *securefs.Directory) error {
		doc, err := read(dir)
		if err != nil {
			return err
		}
		return use(dir, &doc)
	})
}

func withShelf(base string, use func(*securefs.Directory) error) error {
	gate.Lock()
	defer gate.Unlock()
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		return err
	}
	defer dir.Close()
	return use(dir)
}

func read(dir *securefs.Directory) (document, error) {
	file, _, err := openDocument(dir)
	if err != nil || file == nil {
		return document{Version: 1, Items: []item{}}, err
	}
	defer file.Close()
	return decodeDocument(file)
}

func openDocument(dir *securefs.Directory) (*os.File, os.FileInfo, error) {
	file, err := dir.Open(fileName)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if err := peercredentials.ValidateSecurityFileHandle(file); err != nil {
		file.Close()
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil || info.Size() > maxFile {
		file.Close()
		return nil, nil, ErrInvalid
	}
	return file, info, nil
}

func decodeDocument(file *os.File) (document, error) {
	doc := document{Version: 1, Items: []item{}}
	// Keep corrupt files intact. Older clients must also reject newer versions.
	if err := decodeShelfJSON(io.LimitReader(file, maxFile+1), &doc); err != nil ||
		doc.Version != 1 || len(doc.Items) > maxItems || payloadSize(doc.Items) > maxPayload {
		return doc, ErrInvalid
	}
	seen := make(map[string]bool, len(doc.Items))
	for _, item := range doc.Items {
		if !validID(item.ID) || seen[item.ID] || validate(item.Draft, payload.ValidPNGHeader) != nil {
			return doc, ErrInvalid
		}
		seen[item.ID] = true
	}
	return doc, nil
}

func write(base string, dir *securefs.Directory, doc *document) error {
	var info os.FileInfo
	err := replacePrivate(dir, fileName, func(w io.Writer) error {
		return encodeShelfJSON(&shelfWriter{out: w, remaining: maxFile}, doc)
	}, &info)
	if err != nil {
		return err
	}
	searchCache = shelfSearchCache{}
	if info != nil {
		searchCache = shelfSearchCache{base: base, file: info, entries: indexItems(doc.Items)}
	}
	return nil
}

// Count encoded bytes, including base64 and JSON escapes, before each write.
type shelfWriter struct {
	out       io.Writer
	remaining int
}

func (w *shelfWriter) Write(p []byte) (int, error) {
	if len(p) > w.remaining {
		return 0, ErrFull
	}
	n, err := w.out.Write(p)
	w.remaining -= n
	return n, err
}

func writeBytes(data []byte) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	}
}

func writePrivate(dir *securefs.Directory, dest string, data []byte) error {
	return replacePrivate(dir, dest, writeBytes(data), nil)
}

func replacePrivate(dir *securefs.Directory, dest string, emit func(io.Writer) error, info *os.FileInfo) error {
	name, err := stagePrivate(dir, emit, info)
	if err != nil {
		return err
	}
	defer dir.Remove(name)
	return dir.Replace(name, dest)
}

func stagePrivate(dir *securefs.Directory, emit func(io.Writer) error, info *os.FileInfo) (string, error) {
	file, name, err := dir.CreateTemporary(".clipboard-shelf-", 0600)
	if err != nil {
		return "", err
	}
	err = peercredentials.ProtectSecurityFileHandle(file)
	if err == nil {
		err = emit(file)
	}
	if err == nil {
		err = file.Sync()
	}
	// Bind the index to the handle we wrote, never a later replacement at
	// the same path. If Stat fails the next read will rebuild the index.
	if err == nil && info != nil {
		*info, _ = file.Stat()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		_ = dir.Remove(name)
		return "", err
	}
	return name, nil
}

// Batch removal rechecks the complete selection under the shelf lock.
// A stale selection or an unreadable favorites file aborts the whole edit.
func DeleteSelected(base string, selection []string) error {
	if len(selection) == 0 || len(selection) > maxItems {
		return ErrInvalid
	}
	return withDocument(base, func(dir *securefs.Directory, doc *document) error {
		favorites, err := readFavorites(dir)
		if err != nil {
			return err
		}
		ids := map[string]bool{}
		for _, id := range selection {
			if !validID(id) || ids[id] || favorites[id] {
				return ErrInvalid
			}
			ids[id] = true
		}
		return deleteEntries(base, dir, doc, ids)
	})
}
func deleteEntries(base string, dir *securefs.Directory, doc *document, ids map[string]bool) error {
	before := len(doc.Items)
	doc.Items = slices.DeleteFunc(doc.Items, func(v item) bool { return ids[v.ID] })
	if before-len(doc.Items) != len(ids) {
		return os.ErrNotExist
	}
	return deleteManyWithLabels(dir, ids, func() error { return write(base, dir, doc) })
}

func Duplicate(base string, draft Draft) (bool, error) {
	if err := validate(draft, payload.ValidPNG); err != nil {
		return false, err
	}
	found := false
	if len(draft.PNG) == 0 {
		err := withShelf(base, func(dir *securefs.Directory) error {
			entries, err := searchEntries(base, dir)
			if err != nil {
				return err
			}
			// Compare the exact original, not the folded search key or truncated preview.
			found = slices.ContainsFunc(entries, func(entry searchEntry) bool {
				return entry.originalText == draft.Text
			})
			return nil
		})
		return found, err
	}
	err := withShelf(base, func(dir *securefs.Directory) error {
		file, info, err := openDocument(dir)
		if err != nil || file == nil {
			return err
		}
		defer file.Close()
		// The index can rule out a duplicate, but a size match still needs
		// an exact comparison against the same open document.
		if searchCache.base == base && sameShelfFile(searchCache.file, info) &&
			!slices.ContainsFunc(searchCache.entries, func(entry searchEntry) bool {
				return entry.summary.Kind == "png" && entry.bytes == len(draft.PNG)
			}) {
			return nil
		}
		doc, err := decodeDocument(file)
		if err != nil {
			return err
		}
		found = slices.ContainsFunc(doc.Items, func(i item) bool { return draft.Text == i.Text && bytes.Equal(draft.PNG, i.PNG) })
		return nil
	})
	return found, err
}
