//go:build linux || windows

package clipboardshelf

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/productidentity"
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
