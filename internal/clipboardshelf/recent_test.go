//go:build linux || windows

package clipboardshelf

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"testing"
	"time"
)

func TestRecentExpiryDedupAndEviction(t *testing.T) {
	var h Recent
	now := time.Unix(100, 0)
	for i := range 31 {
		if err := h.Record(Draft{Text: fmt.Sprint(i)}, now, 0); err != nil {
			t.Fatal(err)
		}
	}
	items := h.List(now)
	if len(items) != 30 || items[0].Preview != "30" || items[29].Preview != "1" {
		t.Fatal(items)
	}
	if err := h.Record(Draft{Text: "1"}, now, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Read(items[29].ID, now); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale ID", err)
	}
	if got := h.List(now.Add(time.Hour - time.Nanosecond)); len(got) != 30 || got[0].Preview != "1" {
		t.Fatal(got)
	}
	if got := h.List(now.Add(time.Hour)); len(got) != 29 || got[0].Preview != "30" {
		t.Fatal(got)
	}
	h.Remove(items[0].ID)
	if got := h.List(now.Add(25 * time.Hour)); len(got) != 28 {
		t.Fatal(got)
	}
}

func TestRecentDoesNotModifySavedShelf(t *testing.T) {
	base := t.TempDir()
	if err := Add(base, Draft{Text: "saved"}); err != nil {
		t.Fatal(err)
	}
	var h Recent
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := h.Record(Draft{PNG: buf.Bytes()}, now, 24); err != nil {
		t.Fatal(err)
	}
	if h.Record(Draft{PNG: []byte("bad")}, now, 0) == nil || h.Record(Draft{Text: "bad"}, now, 2) == nil {
		t.Fatal("invalid input accepted")
	}
	items := h.List(now)
	if len(items) != 1 || items[0].Kind != "png" {
		t.Fatal(items)
	}
	d, err := h.Read(items[0].ID, now)
	if err != nil || !bytes.Equal(buf.Bytes(), d.PNG) {
		t.Fatal(err)
	}
	if _, err := h.Read(items[0].ID, now.Add(24*time.Hour)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	list, err := List(base, "")
	if err != nil || len(list.Items) != 1 || list.Items[0].Preview != "saved" {
		t.Fatal(list, err)
	}
}
