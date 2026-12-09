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
	ID      string `json:"id"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Preview string `json:"preview"`
}

type document struct {
	Version int    `json:"version"`
	Items   []item `json:"items"`
}

// Only the single-instance desktop workspace owns this store.
var gate sync.Mutex

func List(base, query string) ([]Summary, error) {
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 128 {
		return nil, ErrInvalid
	}
	query = strings.ToLower(strings.TrimSpace(query))
	result := []Summary{}
	err := withDocument(base, func(_ *securefs.Directory, doc *document) error {
		for _, item := range doc.Items {
			if query != "" && !strings.Contains(strings.ToLower(item.Title), query) &&
				!strings.Contains(strings.ToLower(item.Text), query) {
				continue
			}
			summary := Summary{ID: item.ID, Title: item.Title, Kind: "png"}
			if item.Text != "" {
				summary.Kind = "text"
				summary.Preview = item.Text
				for offset, count := 0, 0; offset < len(item.Text); count++ {
					if count == 160 {
						summary.Preview = item.Text[:offset] + "…"
						break
					}
					_, size := utf8.DecodeRuneInString(item.Text[offset:])
					offset += size
				}
			}
			result = append(result, summary)
		}
		return nil
	})
	return result, err
}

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
	err := withDocument(base, func(_ *securefs.Directory, doc *document) error {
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
		doc.Items = slices.Delete(doc.Items, index, index+1)
		if len(doc.Items) == 0 {
			return dir.Remove(fileName)
		}
		return write(dir, doc)
	})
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
	gate.Lock()
	defer gate.Unlock()
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		return err
	}
	defer dir.Close()
	doc, err := read(dir)
	if err != nil {
		return err
	}
	return use(dir, &doc)
}

func read(dir *securefs.Directory) (document, error) {
	doc := document{Version: 1, Items: []item{}}
	file, err := dir.Open(fileName)
	if errors.Is(err, os.ErrNotExist) {
		return doc, nil
	}
	if err != nil {
		return doc, err
	}
	defer file.Close()
	if err := peercredentials.ValidateSecurityFileHandle(file); err != nil {
		return doc, err
	}
	info, err := file.Stat()
	if err != nil || info.Size() > maxFile {
		return doc, ErrInvalid
	}
	// Keep corrupt files intact. Older clients must also reject newer versions.
	dec := json.NewDecoder(io.LimitReader(file, maxFile+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil || doc.Version != 1 || len(doc.Items) > maxItems ||
		payloadSize(doc.Items) > maxPayload || dec.Decode(new(any)) != io.EOF {
		return doc, ErrInvalid
	}
	seen := make(map[string]bool, len(doc.Items))
	for _, item := range doc.Items {
		if id, err := hex.DecodeString(item.ID); err != nil || len(id) != 16 || seen[item.ID] || validate(item.Draft) != nil {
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
	return writePrivate(dir, fileName, data)
}

func writePrivate(dir *securefs.Directory, dest string, data []byte) error {
	file, name, err := dir.CreateTemporary(".clipboard-shelf-", 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(name)
	err = peercredentials.ProtectSecurityFileHandle(file)
	if err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return dir.Replace(name, dest)
}
