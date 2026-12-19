//go:build desktop && (windows || linux)

package workspacehost

import (
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/clipboardshelf"
)

func TestRecentClipboardIsLocalUntilExplicitSave(t *testing.T) {
	s := &WorkspaceService{base: t.TempDir()}
	if state := s.RecentClipboard(true); state.Enabled || state.Images || len(state.Items) != 0 {
		t.Fatal(state)
	}
	s.recent.cancel = func() {}
	if err := s.recent.data.Record(clipboardshelf.Draft{Text: "sample"}, time.Now(), 0); err != nil {
		t.Fatal(err)
	}
	if state := s.RecentClipboard(false); !state.Enabled || state.Items != nil {
		t.Fatal("collapsed shelf must omit previews")
	}
	id := s.RecentClipboard(true).Items[0].ID
	if s.RecentClipboardAction(id, "share") != "invalid" {
		t.Fatal("recent item sent directly")
	}
	if saved := s.ClipboardShelfList(""); saved.Count != 0 {
		t.Fatal(saved)
	}
	if s.RecentClipboardAction(id, "save") != "ok" || s.RecentClipboardAction(id, "save") != "missing" {
		t.Fatal("save must move exactly one item")
	}
	if saved := s.ClipboardShelfList(""); saved.Count != 1 || saved.Items[0].Preview != "sample" {
		t.Fatal(saved)
	}
	if len(s.RecentClipboard(true).Items) != 0 {
		t.Fatal("saved item still in history")
	}
}
