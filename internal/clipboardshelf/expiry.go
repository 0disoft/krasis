//go:build linux || windows

package clipboardshelf

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
)

const expiryFile = "clipboard-shelf-expiry.json"

func readExpiry(dir *securefs.Directory) (map[string]int64, error) {
	f, err := dir.Open(expiryFile)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]int64{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := peercredentials.ValidateSecurityFileHandle(f); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, 8193))
	var values map[string]int64
	if err != nil || len(data) > 8192 || json.Unmarshal(data, &values) != nil || values == nil || len(values) > maxItems {
		return nil, ErrInvalid
	}
	for id, deadline := range values {
		if !validID(id) || deadline <= 0 {
			return nil, ErrInvalid
		}
	}
	return values, nil
}

func SetTemporary(base, id string, enabled bool) error {
	if !validID(id) {
		return ErrInvalid
	}
	return withShelf(base, func(dir *securefs.Directory) error {
		entries, err := searchEntries(base, dir)
		if err != nil {
			return err
		}
		prior, err := readExpiry(dir)
		if err != nil {
			return err
		}
		favorites, err := readFavorites(dir)
		if err != nil {
			return err
		}
		if enabled && favorites[id] {
			return ErrInvalid
		}
		next := map[string]int64{}
		found := false
		for _, entry := range entries {
			itemID := entry.summary.ID
			if itemID == id {
				found = true
				if enabled {
					next[id] = time.Now().Add(24 * time.Hour).UnixMilli()
				}
			} else if deadline := prior[itemID]; deadline > 0 && !favorites[itemID] {
				next[itemID] = deadline
			}
		}
		if !found {
			return os.ErrNotExist
		}
		data, err := json.Marshal(next)
		if err != nil {
			return err
		}
		return writePrivate(dir, expiryFile, data)
	})
}

// Cleanup is lazy on list, under the shelf lock. Missing favorite metadata
// due to an I/O or validation error never authorizes deletion.
func expireSelected(base string, dir *securefs.Directory, entries []searchEntry, deadlines map[string]int64, favorites map[string]bool, now time.Time) (bool, error) {
	ids := map[string]bool{}
	for _, entry := range entries {
		id := entry.summary.ID
		if due := deadlines[id]; due > 0 && due <= now.UnixMilli() && !favorites[id] {
			ids[id] = true
		}
	}
	if len(ids) == 0 {
		return false, nil
	}
	doc, err := read(dir)
	if err != nil {
		return false, err
	}
	return true, deleteEntries(base, dir, &doc, ids)
}
