//go:build linux || windows

package clipboardshelf

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
)

func TestShelfOrganizationAndPreview(t *testing.T) {
	base := t.TempDir()
	if err := Add(base, Draft{Title: "Old", Text: "  echo test\n"}); err != nil {
		t.Fatal(err)
	}
	list, err := List(base, "Old")
	if err != nil || len(list.Items) != 1 {
		t.Fatal(err)
	}
	id := list.Items[0].ID
	if err := SetFavorite(base, id, true); err != nil {
		t.Fatal(err)
	}
	l := Labels{Name: "New", Folder: "Tools", Tags: []string{"CLI", "work"}, Category: "code"}
	if err := SetLabels(base, id, l); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"new", "tools", "cli", "work", "echo"} {
		result, err := List(base, q)
		if err != nil || len(result.Items) != 1 || result.Items[0].Category != "code" || !result.Items[0].Favorite || result.Items[0].Title != "New" {
			t.Fatal(result, err)
		}
	}
	if old, _ := List(base, "Old"); len(old.Items) != 0 {
		t.Fatal(old)
	}
	for _, bad := range []Labels{{Folder: "x\ny"}, {Tags: []string{"x", "X"}}, {Category: "html"}} {
		if !errors.Is(SetLabels(base, id, bad), ErrInvalid) {
			t.Fatal(bad)
		}
	}
	if d, err := Read(base, id); err != nil || d.Text != "  echo test\n" {
		t.Fatal(d, err)
	}
	if err := Delete(base, id); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(SetLabels(base, id, l), os.ErrNotExist) {
		t.Fatal("stale id")
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 640, 320))); err != nil {
		t.Fatal(err)
	}
	if err := Add(base, Draft{PNG: b.Bytes()}); err != nil {
		t.Fatal(err)
	}
	images, err := List(base, "")
	if err != nil || len(images.Items) != 1 {
		t.Fatal(err)
	}
	imageID := images.Items[0].ID
	if err := SetLabels(base, imageID, l); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	data, err := Thumbnail(base, imageID)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 320 || cfg.Height != 160 {
		t.Fatal(cfg, err)
	}
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := writePrivate(dir, labelsFile, []byte("bad")); err != nil {
		t.Fatal(err)
	}
	result, err := List(base, "")
	if err != nil || !result.LabelsUnavailable || len(result.Items) != 1 || SetLabels(base, imageID, Labels{}) == nil {
		t.Fatal(result, err)
	}
}

func TestFailedShelfDeletionPreservesLabels(t *testing.T) {
	base := t.TempDir()
	for index, text := range []string{"first", "second"} {
		if err := Add(base, Draft{Text: text}); err != nil {
			t.Fatal(err)
		}
		list, err := List(base, text)
		if err != nil || len(list.Items) != 1 {
			t.Fatal(list, err)
		}
		id := list.Items[0].ID
		if err := SetLabels(base, id, Labels{Name: "Name " + text, Folder: "Tools", Tags: []string{"work"}, Category: "code"}); err != nil {
			t.Fatal(err)
		}
		err = withDocument(base, func(dir *securefs.Directory, _ *document) error {
			return deleteWithLabels(dir, id, func() error { return os.ErrPermission })
		})
		if !errors.Is(err, os.ErrPermission) {
			t.Fatal("lost deletion error", err)
		}
		got, err := List(base, "work")
		if err != nil || len(got.Items) != index+1 {
			t.Fatal("labels lost", got, err)
		}
		for _, item := range got.Items {
			if item.Title != "Name "+item.Preview || item.Folder != "Tools" || item.Category != "code" {
				t.Fatal(item)
			}
		}
	}
}
