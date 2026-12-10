//go:build (windows || linux) && desktop

package workspacehost

import (
	"errors"
	"os"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type ClipboardShelfResult struct {
	Code                 string                   `json:"code"`
	Items                []clipboardshelf.Summary `json:"items,omitempty"`
	FavoritesUnavailable bool                     `json:"favoritesUnavailable,omitempty"`
}

func (s *WorkspaceService) openClipboardShelf(app *application.App) {
	s.shelfRequested.Store(true)
	app.Event.Emit("krasis:clipboard-shelf")
}

func (s *WorkspaceService) TakeClipboardShelfRequest() bool {
	return s.shelfRequested.Swap(false)
}

func (s *WorkspaceService) ClipboardShelfList(query string) ClipboardShelfResult {
	result, err := clipboardshelf.List(s.base, query)
	return ClipboardShelfResult{Code: shelfCode(err), Items: result.Items, FavoritesUnavailable: result.FavoritesUnavailable}
}

func (s *WorkspaceService) ClipboardShelfSave(draft clipboardshelf.Draft) string {
	return shelfCode(clipboardshelf.Add(s.base, draft))
}

func (s *WorkspaceService) ClipboardShelfSetFavorite(id string, favorite bool) string {
	return shelfCode(clipboardshelf.SetFavorite(s.base, id, favorite))
}

func (s *WorkspaceService) ClipboardShelfDelete(id string) string {
	return shelfCode(clipboardshelf.Delete(s.base, id))
}

func (s *WorkspaceService) ClipboardShelfCopy(id string) string {
	draft, err := clipboardshelf.Read(s.base, id)
	if err != nil {
		return shelfCode(err)
	}
	return s.writeShelfClipboard(draft)
}

func (s *WorkspaceService) ClipboardShelfCopyPlainText(text string) string {
	if err := clipboardshelf.ValidateText(text); err != nil {
		return shelfCode(err)
	}
	return s.writeShelfClipboard(clipboardshelf.Draft{Text: text})
}

func shelfCode(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, clipboardshelf.ErrInvalid):
		return "invalid"
	case errors.Is(err, clipboardshelf.ErrFull):
		return "full"
	case errors.Is(err, os.ErrNotExist):
		return "missing"
	default:
		return "unavailable"
	}
}
