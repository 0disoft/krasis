//go:build linux || windows

package clipboardshelf

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
)

func TestShelfStoresSearchesCopiesAndDeletesTextAndPNG(t *testing.T) {
	base := t.TempDir()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	text := Draft{Title: "  Notes ", Text: strings.Repeat("한", 170) + "\nneedle"}
	picture := Draft{Title: "Diagram", PNG: data.Bytes()}
	for _, draft := range []Draft{text, picture} {
		if err := Add(base, draft); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		query, title, kind string
		value              Draft
	}{{"NEEDLE", "Notes", "text", text}, {"diAGR", "Diagram", "png", picture}} {
		result, err := List(base, tc.query)
		got := result.Items
		if err != nil || len(got) != 1 || got[0].Title != tc.title || got[0].Kind != tc.kind {
			t.Fatal(got, err)
		}
		value, err := Read(base, got[0].ID)
		if err != nil || value.Text != tc.value.Text || !bytes.Equal(value.PNG, tc.value.PNG) {
			t.Fatal("saved data changed", err)
		}
		if tc.kind == "text" && got[0].Preview != strings.Repeat("한", 160)+"…" {
			t.Fatal("preview did not preserve UTF-8 boundary")
		}
		if err := Delete(base, got[0].ID); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(base, got[0].ID); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("deleted item read unexpectedly", err)
		}
	}
	result, err := List(base, "")
	got := result.Items
	if err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestShelfRejectsInvalidInputAndPreservesUnknownFileVersion(t *testing.T) {
	base := t.TempDir()
	for _, draft := range []Draft{
		{}, {Text: "space\x00"}, {Text: strings.Repeat("x", maxText+1)},
		{Title: strings.Repeat("x", 81), Text: "text"},
		{PNG: []byte("not PNG")}, {Text: "mixed", PNG: []byte("not PNG")},
	} {
		if err := Add(base, draft); !errors.Is(err, ErrInvalid) {
			t.Fatalf("expected invalid input rejection, got %v", err)
		}
	}
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		t.Fatal(err)
	}
	const unknown = `{"version":2,"items":[]}`
	if err := writePrivate(dir, fileName, []byte(unknown)); err != nil {
		t.Fatal(err)
	}
	dir.Close()
	if err := Add(base, Draft{Text: "replacement"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("the new schema was accepted", err)
	}
	paths, _ := productidentity.ResolveWindowsPaths(base)
	got, err := os.ReadFile(filepath.Join(paths.Root, "launch", fileName))
	if err != nil || string(got) != unknown {
		t.Fatal("the new schema file was overwritten", err)
	}
}

func TestSelectedShelfDeletionProtectsFavorites(t *testing.T) {
	base := t.TempDir()
	for _, text := range []string{"one", "two", "three"} {
		if err := Add(base, Draft{Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	if found, err := Duplicate(base, Draft{Text: "two"}); err != nil || !found {
		t.Fatal(err)
	}
	list, err := List(base, "")
	if err != nil || list.Count != 3 || list.Bytes != 11 {
		t.Fatal(err, list)
	}
	a, b, c := list.Items[0].ID, list.Items[1].ID, list.Items[2].ID
	if SetFavorite(base, a, true) != nil || DeleteSelected(base, []string{a, b}) == nil {
		t.Fatal("removed favorite")
	}
	if err := DeleteSelected(base, []string{b, c}); err != nil {
		t.Fatal(err)
	}
	if left, err := List(base, ""); err != nil || left.Count != 1 || left.Items[0].ID != a {
		t.Fatal(left, err)
	}
}

func TestTemporaryShelfCleanup(t *testing.T) {
	base := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		for _, v := range []string{"one", "two", "three"} {
			if err := Add(base, Draft{Text: v}); err != nil {
				t.Fatal(err)
			}
		}
		items, err := List(base, "")
		if err != nil || len(items.Items) != 3 {
			t.Fatal(err)
		}
		for _, item := range items.Items[:2] {
			if err := SetTemporary(base, item.ID, true); err != nil {
				t.Fatal(err)
			}
		}
		if err := SetFavorite(base, items.Items[0].ID, true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(25 * time.Hour)
		result, err := List(base, "")
		if err != nil || result.Count != 2 || !result.Items[0].Favorite || result.Items[0].Expires != 0 || result.Items[1].ID != items.Items[2].ID {
			t.Fatal(result, err)
		}
	})
}

func TestFailedFavoritePreservesOriginalExpiry(t *testing.T) {
	base := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		if err := Add(base, Draft{Text: "temporary"}); err != nil {
			t.Fatal(err)
		}
		list, err := List(base, "")
		if err != nil || len(list.Items) != 1 {
			t.Fatal(list, err)
		}
		id := list.Items[0].ID
		if err := SetTemporary(base, id, true); err != nil {
			t.Fatal(err)
		}
		due := time.Now().Add(24 * time.Hour).UnixMilli()
		time.Sleep(20 * time.Hour)
		err = withDocument(base, func(dir *securefs.Directory, _ *document) error {
			return cancelExpiryAndCommit(dir, id, func() error {
				current, err := readExpiry(dir)
				if err != nil || current[id] != 0 {
					t.Fatalf("timer was not cleared before commit: %v, %v", current, err)
				}
				return os.ErrPermission
			})
		})
		if !errors.Is(err, os.ErrPermission) {
			t.Fatal("lost favorite write error", err)
		}
		list, err = List(base, "")
		if err != nil || len(list.Items) != 1 || list.Items[0].Favorite || list.Items[0].Expires != due {
			t.Fatal("original deadline not restored", list, err)
		}
		time.Sleep(4 * time.Hour)
		if list, err = List(base, ""); err != nil || list.Count != 0 {
			t.Fatal("temporary item survived its original deadline", list, err)
		}
	})
}

func TestExpiryWaitsForReadableFavorites(t *testing.T) {
	base := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		for _, text := range []string{"keep", "expire"} {
			if err := Add(base, Draft{Text: text}); err != nil {
				t.Fatal(err)
			}
		}
		items := listItems(t, base, "")
		if len(items) != 2 {
			t.Fatal(items)
		}
		for _, item := range items {
			if err := SetTemporary(base, item.ID, true); err != nil {
				t.Fatal(err)
			}
		}
		dir, err := productidentity.PrepareLaunch(base)
		if err != nil {
			t.Fatal(err)
		}
		defer dir.Close()
		if err := writePrivate(dir, favoritesFile, []byte(`{"version":2,"ids":[]}`)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(24 * time.Hour)
		got, err := List(base, "")
		if err != nil || !got.FavoritesUnavailable || len(got.Items) != 2 {
			t.Fatal("cleanup ran without readable favorites", got, err)
		}
		for _, item := range items {
			if draft, err := Read(base, item.ID); err != nil || draft.Text != item.Preview {
				t.Fatal("expired original lost during outage", draft, err)
			}
		}
		// Restore the favorites file independently, leaving both old timers in place.
		keep, expire := items[1].ID, items[0].ID
		if err := writePrivate(dir, favoritesFile, []byte(`{"version":1,"ids":["`+keep+`"]}`)); err != nil {
			t.Fatal(err)
		}
		got, err = List(base, "")
		if err != nil || got.FavoritesUnavailable || len(got.Items) != 1 || got.Items[0].ID != keep || !got.Items[0].Favorite {
			t.Fatal("cleanup did not respect restored favorites", got, err)
		}
		if _, err := Read(base, expire); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("expired non-favorite still stored", err)
		}
	})
}

func TestShelfJSONRequiresOneDocumentWithKnownFields(t *testing.T) {
	var doc document
	if err := decodeShelfJSON(strings.NewReader(`{"Version":1,"Items":[{"Title":"메모","Text":"내용"}]}  `), &doc); err != nil ||
		doc.Version != 1 || len(doc.Items) != 1 || doc.Items[0].Title != "메모" || doc.Items[0].Text != "내용" {
		t.Fatalf("legacy fields: %+v, %v", doc, err)
	}
	for _, input := range []string{
		`{"version":1,"extra":true}`,
		`{"version":1,"items":[{"extra":true}]}`,
		`{"version":1} null`,
		`{"version":1} !`,
		`{"version":1,"items":[`,
	} {
		if err := decodeShelfJSON(strings.NewReader(input), new(document)); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}

func TestShelfEncodedSizeLimit(t *testing.T) {
	doc := document{Version: 1, Items: []item{
		{Draft: Draft{Text: "<메모>&\n"}},
		{Draft: Draft{PNG: bytes.Repeat([]byte{255}, 65536)}},
	}}
	want, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w := &shelfWriter{out: &buf, remaining: len(want)}
	if err := encodeShelfJSON(w, &doc); err != nil || !bytes.Equal(buf.Bytes(), want) || w.remaining != 0 {
		t.Fatal("shelf encoding changed at exact limit", err)
	}
	buf.Reset()
	w.remaining = len(want) - 1
	if err := encodeShelfJSON(w, &doc); !errors.Is(err, ErrFull) || buf.Len() > len(want)-1 {
		t.Fatal("encoded size overflow", err)
	}
}
