//go:build linux || windows

package clipboardshelf

import (
	"bytes"
	"image"
	"image/png"
	"math/rand/v2"
	"strings"
	"testing"
)

func BenchmarkIndexedShelfActions(b *testing.B) {
	base := b.TempDir()
	var buf bytes.Buffer
	pic := image.NewGray(image.Rect(0, 0, 2048, 1792))
	_, _ = rand.NewChaCha8([32]byte{8}).Read(pic.Pix)
	if err := png.Encode(&buf, pic); err != nil {
		b.Fatal(err)
	}
	for range 4 {
		if err := Add(base, Draft{PNG: buf.Bytes()}); err != nil {
			b.Fatal(err)
		}
	}
	text := strings.Repeat("Case Sensitive snippet\n", 20)
	if err := Add(base, Draft{Text: text}); err != nil {
		b.Fatal(err)
	}
	list, err := List(base, "snippet")
	if err != nil || len(list.Items) != 1 {
		b.Fatal(err)
	}
	id := list.Items[0].ID
	b.Run("SaveAndList", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := Add(base, Draft{Text: "new note"}); err != nil {
				b.Fatal(err)
			}
			result, err := List(base, "")
			if err != nil || len(result.Items) != 6 || result.Items[0].Preview != "new note" {
				b.Fatal("unexpected shelf after save", err)
			}
			b.StopTimer()
			if err := Delete(base, result.Items[0].ID); err != nil {
				b.Fatal(err)
			}
			b.StartTimer()
		}
	})
	b.Run("DuplicateNewPNG", func(b *testing.B) {
		var next bytes.Buffer
		if err := png.Encode(&next, pic.SubImage(image.Rect(0, 0, 1280, 720))); err != nil {
			b.Fatal(err)
		}
		draft := Draft{PNG: next.Bytes()}
		b.ReportAllocs()
		for b.Loop() {
			if found, err := Duplicate(base, draft); err != nil || found {
				b.Fatal(found, err)
			}
		}
	})
	b.Run("DuplicateText", func(b *testing.B) {
		draft := Draft{Text: "new text"}
		for b.Loop() {
			if found, err := Duplicate(base, draft); err != nil || found {
				b.Fatal(found, err)
			}
		}
	})
	b.Run("ToggleExpiry", func(b *testing.B) {
		enabled := true
		for b.Loop() {
			if err := SetTemporary(base, id, enabled); err != nil {
				b.Fatal(err)
			}
			if _, err := List(base, "snippet"); err != nil {
				b.Fatal(err)
			}
			enabled = !enabled
		}
	})
	b.Run("CopyText", func(b *testing.B) {
		for b.Loop() {
			if v, err := Read(base, id); err != nil || v.Text != text {
				b.Fatal(err)
			}
		}
	})
	b.Run("Organize", func(b *testing.B) {
		for b.Loop() {
			if err := SetLabels(base, id, Labels{Folder: "Code"}); err != nil {
				b.Fatal(err)
			}
		}
	})
}
