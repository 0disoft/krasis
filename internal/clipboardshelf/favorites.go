//go:build linux || windows

package clipboardshelf

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
)

const favoritesFile = "clipboard-shelf-favorites.json"
const maxFavoritesFile = 8 << 10

type favoritesDocument struct {
	Version int      `json:"version"`
	IDs     []string `json:"ids"`
}

func readFavorites(dir *securefs.Directory) (map[string]bool, error) {
	file, err := dir.Open(favoritesFile)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if err := peercredentials.ValidateSecurityFileHandle(file); err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || info.Size() > maxFavoritesFile {
		return nil, ErrInvalid
	}
	var doc favoritesDocument
	decoder := json.NewDecoder(io.LimitReader(file, maxFavoritesFile+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil || doc.Version != 1 || len(doc.IDs) > maxItems || decoder.Decode(new(any)) != io.EOF {
		return nil, ErrInvalid
	}
	ids := make(map[string]bool, len(doc.IDs))
	for _, id := range doc.IDs {
		if !validID(id) || ids[id] {
			return nil, ErrInvalid
		}
		ids[id] = true
	}
	return ids, nil
}

func SetFavorite(base, id string, favorite bool) error {
	if !validID(id) {
		return ErrInvalid
	}
	gate.Lock()
	defer gate.Unlock()
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		return err
	}
	defer dir.Close()
	entries, err := searchEntries(base, dir)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(entries, func(entry searchEntry) bool { return entry.summary.ID == id }) {
		return os.ErrNotExist
	}
	favorites, err := readFavorites(dir)
	if err != nil {
		return err
	}
	// Starring an item cancels an active timer even after later unpinning.
	cancelExpiry := favorite || favorites[id]
	favorites[id] = favorite
	doc := favoritesDocument{Version: 1, IDs: []string{}}
	// Ignore IDs deleted by either version. This also keeps the sidecar bounded.
	for _, entry := range entries {
		if favorites[entry.summary.ID] {
			doc.IDs = append(doc.IDs, entry.summary.ID)
		}
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	commit := func() error { return writePrivate(dir, favoritesFile, data) }
	if !cancelExpiry {
		return commit()
	}
	return cancelExpiryAndCommit(dir, id, commit)
}

func cancelExpiryAndCommit(dir *securefs.Directory, id string, commit func() error) error {
	deadlines, err := readExpiry(dir)
	if err != nil {
		return err
	}
	if deadlines[id] == 0 {
		return commit()
	}

	// Reserve the original deadlines before either write, even if the second
	// write exhausts the available space.
	prior, err := json.Marshal(deadlines)
	if err != nil {
		return err
	}
	backup, err := stagePrivate(dir, prior)
	if err != nil {
		return err
	}
	defer dir.Remove(backup)
	delete(deadlines, id)
	data, err := json.Marshal(deadlines)
	if err != nil {
		return err
	}
	if err := writePrivate(dir, expiryFile, data); err != nil {
		return err
	}
	if err := commit(); err != nil {
		return errors.Join(err, dir.Replace(backup, expiryFile))
	}
	return nil
}
