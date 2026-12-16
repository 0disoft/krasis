//go:build (windows || linux) && desktop

package workspacehost

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"time"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type ClipboardShelfResult struct {
	Count                int                      `json:"count"`
	Bytes                int                      `json:"bytes"`
	LabelsUnavailable    bool                     `json:"labelsUnavailable,omitempty"`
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
	return ClipboardShelfResult{Code: shelfCode(err), Items: result.Items, Count: result.Count, Bytes: result.Bytes, LabelsUnavailable: result.LabelsUnavailable, FavoritesUnavailable: result.FavoritesUnavailable}
}

func (s *WorkspaceService) ClipboardShelfSave(draft clipboardshelf.Draft) string {
	return shelfCode(clipboardshelf.Add(s.base, draft))
}

func (s *WorkspaceService) ClipboardShelfSetFavorite(id string, favorite bool) string {
	return shelfCode(clipboardshelf.SetFavorite(s.base, id, favorite))
}

func (s *WorkspaceService) ClipboardShelfLabels(id string, l clipboardshelf.Labels) string {
	return shelfCode(clipboardshelf.SetLabels(s.base, id, l))
}
func (s *WorkspaceService) ClipboardShelfThumbnail(id string) string {
	data, err := clipboardshelf.Thumbnail(s.base, id)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(data)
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

// Keep the raw payload in native code. The renderer sees only the offer,
// and the destination uses the same private clipboard marker as local copies.
func (s *WorkspaceService) shelfRequest(request localapi.ClipboardRequest) localapi.ClipboardResult {
	fail := localapi.ClipboardResult{Code: "unavailable"}
	if !s.live() || !request.Valid() {
		return fail
	}
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return fail
	}
	reply, err := client.Clipboard(ctx, request)
	if err != nil {
		return fail
	}
	return reply
}

func (s *WorkspaceService) ClipboardShelfOffer(id, peer string) string {
	return s.shelfRequest(localapi.ClipboardRequest{Action: "SHELF_OFFER", Peer: peer, ShelfID: id}).Code
}
func (s *WorkspaceService) ClipboardShelfOffers() []peerupdate.ShelfPending {
	return s.shelfRequest(localapi.ClipboardRequest{Action: "SHELF_OFFERS"}).Offers
}
func (s *WorkspaceService) ClipboardShelfDecide(peer, id string, accept bool) string {
	action := "SHELF_DECLINE"
	if accept {
		action = "SHELF_ACCEPT"
	}
	reply := s.shelfRequest(localapi.ClipboardRequest{Action: action, Peer: peer, ShelfID: id})
	if reply.Code != "ok" || !accept {
		return reply.Code
	}
	if reply.Value.Format == "png" && peerupdate.ValidClipboardImage("png", reply.Value.Data) {
		return s.writeShelfClipboard(clipboardshelf.Draft{PNG: reply.Value.Data})
	}
	if reply.Value.Format == "" && clipboardshelf.ValidateText(reply.Value.Text) == nil {
		return s.writeShelfClipboard(clipboardshelf.Draft{Text: reply.Value.Text})
	}
	return "rejected"
}

func (s *WorkspaceService) ClipboardShelfDeleteSelected(ids []string) string {
	return shelfCode(clipboardshelf.DeleteSelected(s.base, ids))
}
func (s *WorkspaceService) ClipboardShelfCheck(draft clipboardshelf.Draft) string {
	found, err := clipboardshelf.Duplicate(s.base, draft)
	if err != nil {
		return shelfCode(err)
	}
	if found {
		return "duplicate"
	}
	return "ok"
}

func (s *WorkspaceService) ClipboardShelfTemporary(id string, enabled bool) string {
	return shelfCode(clipboardshelf.SetTemporary(s.base, id, enabled))
}
