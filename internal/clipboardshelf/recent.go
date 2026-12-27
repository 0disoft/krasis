//go:build linux || windows

package clipboardshelf

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"os"
	"slices"
	"time"

	"github.com/0disoft/krasis/internal/clipboardshelf/payload"
)

// Recent belongs to one desktop session. The workspace serializes access.
// It never opens the saved shelf or uses the clipboard sharing transport.
type Recent struct {
	entries []recentEntry
}

type recentEntry struct {
	item
	until time.Time
}

func (r *Recent) Expire(now time.Time) {
	r.entries = slices.DeleteFunc(r.entries, func(v recentEntry) bool { return !v.until.IsZero() && !now.Before(v.until) })
}

func (r *Recent) Remove(id string) {
	r.entries = slices.DeleteFunc(r.entries, func(v recentEntry) bool { return v.ID == id })
}

// PreparedRecent holds a validated clipboard selection. The producer transfers
// ownership of the PNG buffer and must not modify it after preparation.
type PreparedRecent struct {
	draft Draft
	hours int
}

func PrepareRecent(d Draft, hours int) (PreparedRecent, error) {
	if hours != 0 && hours != 1 && hours != 24 || d.Title != "" || validate(d, payload.ValidPNG) != nil {
		return PreparedRecent{}, ErrInvalid
	}
	return PreparedRecent{draft: d, hours: hours}, nil
}

func (r *Recent) Record(d Draft, now time.Time, hours int) error {
	prepared, err := PrepareRecent(d, hours)
	if err != nil {
		return err
	}
	return r.RecordPrepared(prepared, now)
}

func (r *Recent) RecordPrepared(prepared PreparedRecent, now time.Time) error {
	d, hours := prepared.draft, prepared.hours
	if d.Text == "" && len(d.PNG) == 0 {
		return ErrInvalid
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	entry := recentEntry{item: item{ID: hex.EncodeToString(id[:]), Draft: d}}
	if hours > 0 {
		entry.until = now.Add(time.Duration(hours) * time.Hour)
	}
	r.Expire(now)
	r.entries = slices.DeleteFunc(r.entries, func(v recentEntry) bool { return v.Text == d.Text && bytes.Equal(v.PNG, d.PNG) })
	r.entries = slices.Insert(r.entries, 0, entry)
	size := 0
	for i, v := range r.entries {
		size += len(v.Text) + len(v.PNG)
		if i >= 30 || size > maxPayload {
			r.entries = slices.Delete(r.entries, i, len(r.entries))
			break
		}
	}
	return nil
}

func (r *Recent) Read(id string, now time.Time) (Draft, error) {
	r.Expire(now)
	for _, v := range r.entries {
		if v.ID == id {
			return v.Draft, nil
		}
	}
	return Draft{}, os.ErrNotExist
}

func (r *Recent) List(now time.Time) []Summary {
	r.Expire(now)
	items := make([]Summary, 0, len(r.entries))
	for _, v := range r.entries {
		items = append(items, summarize(v.item))
	}
	return items
}
