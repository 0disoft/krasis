//go:build linux || windows

package clipboardshelf

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
)

const labelsFile = "clipboard-shelf-labels.json"
const maxLabelsBytes = 256 << 10

// Display-only labels are kept out of the v1 content file and never shared.
type Labels struct {
	Name     string   `json:"name"`
	Folder   string   `json:"folder"`
	Tags     []string `json:"tags"`
	Category string   `json:"category"`
}

type labelDocument struct {
	Version int               `json:"version"`
	Entries map[string]Labels `json:"entries"`
}

func labelOK(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && strings.TrimSpace(s) == s && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) < 0
}
func (l Labels) valid() bool {
	if !labelOK(l.Name, 80) || !labelOK(l.Folder, 48) || len(l.Tags) > 8 || !slices.Contains([]string{"", "phrase", "code"}, l.Category) {
		return false
	}
	for i, tag := range l.Tags {
		if tag == "" || strings.Contains(tag, ",") || !labelOK(tag, 32) {
			return false
		}
		for _, prev := range l.Tags[:i] {
			if strings.EqualFold(prev, tag) {
				return false
			}
		}
	}
	return true
}
func readLabels(dir *securefs.Directory) (map[string]Labels, error) {
	f, err := dir.Open(labelsFile)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]Labels{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := peercredentials.ValidateSecurityFileHandle(f); err != nil {
		return nil, err
	}
	r := &io.LimitedReader{R: f, N: maxLabelsBytes + 1}
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	var doc labelDocument
	if d.Decode(&doc) != nil || d.Decode(new(any)) != io.EOF || r.N == 0 || doc.Version != 1 || doc.Entries == nil || len(doc.Entries) > maxItems {
		return nil, ErrInvalid
	}
	for id, l := range doc.Entries {
		if !validID(id) || !l.valid() {
			return nil, ErrInvalid
		}
	}
	return doc.Entries, nil
}
func SetLabels(base, id string, l Labels) error {
	if !validID(id) || !l.valid() {
		return ErrInvalid
	}
	return withShelf(base, func(dir *securefs.Directory) error {
		entries, err := searchEntries(base, dir)
		if err != nil {
			return err
		}
		labels, err := readLabels(dir)
		if err != nil {
			return err
		}
		next := labelDocument{Version: 1, Entries: map[string]Labels{}}
		for _, entry := range entries {
			v := entry.summary
			if v.ID == id {
				if v.Kind == "png" && l.Category != "" {
					return ErrInvalid
				}
				next.Entries[id] = l
			} else if old, ok := labels[v.ID]; ok {
				next.Entries[v.ID] = old
			}
		}
		if _, ok := next.Entries[id]; !ok {
			return os.ErrNotExist
		}
		return writeLabels(dir, next)
	})
}
func writeLabels(dir *securefs.Directory, doc labelDocument) error {
	if len(doc.Entries) == 0 {
		return dir.Remove(labelsFile)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if len(data) > maxLabelsBytes {
		return ErrFull
	}
	return writePrivate(dir, labelsFile, data)
}

// Decode only on explicit request. Do not retain the original image in the
// renderer or in the searchable summaries.
func Thumbnail(base, id string) ([]byte, error) {
	d, err := Read(base, id)
	if err != nil {
		return nil, err
	}
	return DraftThumbnail(d)
}

func DraftThumbnail(d Draft) ([]byte, error) {
	src, err := png.Decode(bytes.NewReader(d.PNG))
	if err != nil {
		return nil, ErrInvalid
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	scale := max(w, h, 320)
	out := image.NewNRGBA(image.Rect(0, 0, max(1, w*320/scale), max(1, h*320/scale)))
	for y := 0; y < out.Bounds().Dy(); y++ {
		for x := 0; x < out.Bounds().Dx(); x++ {
			out.Set(x, y, src.At(x*w/out.Bounds().Dx(), y*h/out.Bounds().Dy()))
		}
	}
	var buf bytes.Buffer
	err = png.Encode(&buf, out)
	return buf.Bytes(), err
}
