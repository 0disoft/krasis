//go:build linux || windows

package clipboardshelf

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/productidentity"
)

func TestFavoritesPersistSeparatelyAndSearchUsesFullText(t *testing.T) {
	base := t.TempDir()
	a := Draft{Title: "Original", Text: strings.Repeat("你", 175) + " résumé"}
	b := Draft{Title: "Recent", Text: "Résumé"}
	for _, draft := range []Draft{a, b} {
		if err := Add(base, draft); err != nil {
			t.Fatal(err)
		}
	}
	first := listItems(t, base, "RÉSUMÉ")
	if len(first) != 2 || first[0].Title != b.Title || first[1].Title != a.Title {
		t.Fatalf("unexpected initial order: %+v", first)
	}
	id := first[1].ID
	paths, err := productidentity.ResolveWindowsPaths(base)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(paths.Root, "launch", fileName)
	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetFavorite(base, id, true); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("favorite rewrote the v1 shelf: %v", err)
	}
	gate.Lock()
	searchCache = shelfSearchCache{}
	gate.Unlock()
	got := listItems(t, base, "RÉSUMÉ")
	if len(got) != 2 || got[0].ID != id || !got[0].Favorite || got[1].Favorite {
		t.Fatalf("lost persisted favorite in search: %+v", got)
	}
	draft, err := Read(base, id)
	if err != nil || draft.Text != a.Text || draft.Title != a.Title {
		t.Fatalf("copy did not read the original: %+v, %v", draft, err)
	}
	if err := SetFavorite(base, id, false); err != nil {
		t.Fatal(err)
	}
	if got := listItems(t, base, ""); len(got) != 2 || got[0].Title != b.Title || got[1].Favorite {
		t.Fatalf("favorite did not clear: %+v", got)
	}
	if err := Delete(base, id); err != nil {
		t.Fatal(err)
	}
	if err := SetFavorite(base, id, true); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("favorited a deleted item: %v", err)
	}
}

func TestSearchRefreshesAfterLegacyAtomicReplacement(t *testing.T) {
	base := t.TempDir()
	if err := Add(base, Draft{Title: "before", Text: "first"}); err != nil {
		t.Fatal(err)
	}
	got := listItems(t, base, "before")
	if len(got) != 1 {
		t.Fatalf("initial shelf search returned %+v", got)
	}
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	old, err := read(dir)
	if err != nil {
		t.Fatal(err)
	}
	old.Items[0].Title = "change"
	paths, err := productidentity.ResolveWindowsPaths(base)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(paths.Root, "launch", fileName)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	// The old app replaces the v1 document with no in-process cache signal.
	if err := writePrivate(dir, fileName, encoded); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	updated := listItems(t, base, "change")
	if len(updated) != 1 || updated[0].ID != got[0].ID || updated[0].Title != "change" {
		t.Fatalf("search returned a stale or missing row after replacement: %+v", updated)
	}
	if err := writePrivate(dir, fileName, []byte(`{"version":2,"items":[]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := List(base, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cached shelf bypassed validation: %v", err)
	}
}

func TestUnreadableFavoritesLeaveSearchAndCopyAvailable(t *testing.T) {
	base := t.TempDir()
	if err := Add(base, Draft{Text: "available"}); err != nil {
		t.Fatal(err)
	}
	id := listItems(t, base, "")[0].ID
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := writePrivate(dir, favoritesFile, []byte(`{"version":2,"ids":[]}`)); err != nil {
		t.Fatal(err)
	}
	got, err := List(base, "available")
	if err != nil || !got.FavoritesUnavailable || len(got.Items) != 1 || got.Items[0].Favorite {
		t.Fatalf("shelf unavailable after an invalid preferences file: %+v, %v", got, err)
	}
	if err := SetFavorite(base, id, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("overwrote a newer preferences document: %v", err)
	}
	if draft, err := Read(base, id); err != nil || draft.Text != "available" {
		t.Fatalf("failed to read the shelf original: %+v, %v", draft, err)
	}
}

func listItems(t *testing.T, base, query string) []Summary {
	t.Helper()
	result, err := List(base, query)
	if err != nil {
		t.Fatal(err)
	}
	return result.Items
}

func BenchmarkImageShelfSearch(b *testing.B) {
	var pngData bytes.Buffer
	picture := image.NewNRGBA(image.Rect(0, 0, 1024, 896))
	random := rand.NewChaCha8([32]byte{1})
	if _, err := random.Read(picture.Pix); err != nil {
		b.Fatal(err)
	}
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&pngData, picture); err != nil {
		b.Fatal(err)
	}
	base := b.TempDir()
	for range 4 {
		if err := Add(base, Draft{Title: "Image", PNG: pngData.Bytes()}); err != nil {
			b.Fatal(err)
		}
	}
	b.Logf("PNG payload: %d bytes", 4*pngData.Len())
	for _, tc := range []struct {
		name string
		cold bool
	}{{"Reload", true}, {"Cached", false}} {
		b.Run(tc.name, func(b *testing.B) {
			if _, err := List(base, "image"); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if tc.cold {
					gate.Lock()
					searchCache = shelfSearchCache{}
					gate.Unlock()
				}
				result, err := List(base, "image")
				if err != nil || len(result.Items) != 4 {
					b.Fatalf("search = %d items, %v", len(result.Items), err)
				}
			}
		})
	}
}

func TestIndexedActionsRespectLegacyReplacement(t *testing.T) {
	base := t.TempDir()
	if err := Add(base, Draft{Text: "Original"}); err != nil {
		t.Fatal(err)
	}
	id := listItems(t, base, "")[0].ID
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	old, err := read(dir)
	if err != nil {
		t.Fatal(err)
	}
	old.Items[0].Text = "Replaced"
	data, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := writePrivate(dir, fileName, data); err != nil {
		t.Fatal(err)
	}
	if draft, err := Read(base, id); err != nil || draft.Text != "Replaced" {
		t.Fatal(draft, err)
	}
	for _, text := range []string{"Original", "Replaced", "replaced"} {
		if found, err := Duplicate(base, Draft{Title: "different title", Text: text}); err != nil || found != (text == "Replaced") {
			t.Fatalf("duplicate after replacement for %q: %v, %v", text, found, err)
		}
	}
	if err := writePrivate(dir, fileName, []byte(`{"version":1,"items":[]}`)); err != nil {
		t.Fatal(err)
	}
	if err := SetLabels(base, id, Labels{Name: "Gone"}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale label edit: %v", err)
	}
}

func TestTemporaryUsesCurrentShelfIDsAfterReplacement(t *testing.T) {
	base := t.TempDir()
	if err := Add(base, Draft{Text: "temporary"}); err != nil {
		t.Fatal(err)
	}
	id := listItems(t, base, "")[0].ID
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	doc, err := read(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Replace just the ID, keeping the document size unchanged.
	next := strings.Repeat("b", 32)
	if id == next {
		next = strings.Repeat("a", 32)
	}
	doc.Items[0].ID = next
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := writePrivate(dir, fileName, data); err != nil {
		t.Fatal(err)
	}
	if err := SetTemporary(base, id, true); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale expiry edit", err)
	}
	for _, enabled := range []bool{true, false} {
		if err := SetTemporary(base, next, enabled); err != nil {
			t.Fatal(err)
		}
		items := listItems(t, base, "")
		if len(items) != 1 || items[0].ID != next || (items[0].Expires > 0) != enabled {
			t.Fatalf("expiry enabled=%v: %+v", enabled, items)
		}
	}
}

func TestIndexedPNGDuplicateRequiresExactBytesAndCurrentFile(t *testing.T) {
	base := t.TempDir()
	picture := func(width int, pixel byte) Draft {
		img := image.NewGray(image.Rect(0, 0, width, 1))
		img.Pix[0] = pixel
		var buf bytes.Buffer
		encoder := png.Encoder{CompressionLevel: png.NoCompression}
		if err := encoder.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return Draft{PNG: buf.Bytes()}
	}
	original, different, larger := picture(4, 1), picture(4, 2), picture(32, 3)
	if len(original.PNG) != len(different.PNG) || len(original.PNG) == len(larger.PNG) {
		t.Fatal("unexpected PNG fixture sizes")
	}
	if err := Add(base, original); err != nil {
		t.Fatal(err)
	}
	// A filtered view still indexes all images.
	if len(listItems(t, base, "no match")) != 0 {
		t.Fatal("unexpected search result")
	}
	check := func(d Draft, want bool) {
		t.Helper()
		if got, err := Duplicate(base, d); err != nil || got != want {
			t.Fatalf("duplicate = %v, %v, want %v", got, err, want)
		}
	}
	check(larger, false)
	check(different, false)
	check(original, true)
	if err := Add(base, larger); err != nil {
		t.Fatal(err)
	}
	check(larger, true)
}
