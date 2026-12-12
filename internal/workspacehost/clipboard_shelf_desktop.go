//go:build (windows || linux) && desktop

package workspacehost

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/0disoft/krasis/internal/localapi"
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

// ClipboardShelfShare sends only the selected local ID to the current agent.
// No shelf bytes are read by the webview or installed on the local clipboard.
func (s *WorkspaceService) ClipboardShelfShare(id, peer string) string {
	request := localapi.ClipboardRequest{Action: "SHARE_SHELF", Peer: peer, ShelfID: id}
	if !s.live() || !request.Valid() {
		return "invalid"
	}
	s.clipGate.Lock()
	defer s.clipGate.Unlock()
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return "unavailable"
	}
	info, err := client.Runtime(ctx)
	if err != nil {
		return "unavailable"
	}
	if info.Generation < 622 {
		return "share_update"
	}
	result, err := client.Clipboard(ctx, request)
	if err != nil {
		return "unavailable"
	}
	return result.Code
}
