//go:build linux || windows

// Package clipboardshelf stores manually saved clipboard items for the current user.
package clipboardshelf

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
)

const (
	fileName   = "clipboard-shelf.json"
	maxItems   = 100
	maxText    = 64 << 10
	maxPNG     = 8 << 20
	maxPayload = 16 << 20
	maxFile    = 24 << 20
	maxPixels  = 8 << 20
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
	if err := validate(draft); err != nil {
		return err
	}
	if len(draft.PNG) > 0 {
		if _, err := png.Decode(bytes.NewReader(draft.PNG)); err != nil {
			return ErrInvalid
		}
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
		return write(dir, doc)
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
			return write(dir, doc)
		})
	})
}

func deleteWithLabels(dir *securefs.Directory, id string, commit func() error) error {
	// A missing or unreadable sidecar must not block content removal.
	labels, err := readLabels(dir)
	if _, exists := labels[id]; err != nil || !exists {
		return commit()
	}

	// Reserve rollback data before changing either file. A failed content
	// write may leave no space to create a replacement labels file.
	doc := labelDocument{Version: 1, Entries: labels}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	backup, err := stagePrivate(dir, data)
	if err != nil {
		return err
	}
	defer dir.Remove(backup)
	delete(labels, id)
	if err := writeLabels(dir, doc); err != nil {
		return err
	}
	if err := commit(); err != nil {
		return errors.Join(err, dir.Replace(backup, labelsFile))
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
	if strings.TrimSpace(text) == "" || len(text) > maxText || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return ErrInvalid
	}
	return nil
}

func validate(draft Draft) error {
	if !utf8.ValidString(draft.Title) || utf8.RuneCountInString(draft.Title) > 80 ||
		strings.ContainsAny(draft.Title, "\x00\r\n") {
		return ErrInvalid
	}
	if len(draft.PNG) == 0 {
		return ValidateText(draft.Text)
	}
	if draft.Text != "" || len(draft.PNG) > maxPNG {
		return ErrInvalid
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(draft.PNG))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPixels/cfg.Height {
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
	dec := json.NewDecoder(io.LimitReader(file, maxFile+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil || doc.Version != 1 || len(doc.Items) > maxItems ||
		payloadSize(doc.Items) > maxPayload || dec.Decode(new(any)) != io.EOF {
		return doc, ErrInvalid
	}
	seen := make(map[string]bool, len(doc.Items))
	for _, item := range doc.Items {
		if !validID(item.ID) || seen[item.ID] || validate(item.Draft) != nil {
			return doc, ErrInvalid
		}
		seen[item.ID] = true
	}
	return doc, nil
}

func write(dir *securefs.Directory, doc *document) error {
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if len(data) > maxFile {
		return ErrFull
	}
	if err := writePrivate(dir, fileName, data); err != nil {
		return err
	}
	searchCache = shelfSearchCache{}
	return nil
}

func writePrivate(dir *securefs.Directory, dest string, data []byte) error {
	name, err := stagePrivate(dir, data)
	if err != nil {
		return err
	}
	defer dir.Remove(name)
	return dir.Replace(name, dest)
}

func stagePrivate(dir *securefs.Directory, data []byte) (string, error) {
	file, name, err := dir.CreateTemporary(".clipboard-shelf-", 0600)
	if err != nil {
		return "", err
	}
	err = peercredentials.ProtectSecurityFileHandle(file)
	if err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		_ = dir.Remove(name)
		return "", err
	}
	return name, nil
}
