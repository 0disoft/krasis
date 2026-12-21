package residentagent

import (
	"bytes"
	"context"
	"strings"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

func (o *Operations) DesktopClipboard(ctx context.Context, retryPeer string) localapi.ClipboardAccessStatus {
	if o.updates == nil {
		return localapi.ClipboardAccessStatus{Code: "unavailable"}
	}
	if retryPeer != "" && (!o.updateAuthorized(ctx, "", retryPeer) || !o.updates.RetryClipboardAccess(retryPeer)) {
		return localapi.ClipboardAccessStatus{Code: "rejected"}
	}
	now := time.Now()
	peer, access, transfer, observation, scope := o.updates.DesktopClipboardPolicy(now)
	return localapi.ClipboardAccessStatus{
		Code: "ok", Peer: peer, Access: access, Scope: scope, TextOnly: scope == "session",
		PeerAccess:  o.updates.InspectWorkspace(peer, now).Capabilities.ClipboardAccess,
		Transfer:    localapi.ClipboardTransferStatus(transfer),
		Observation: observation,
	}
}

func (o *Operations) Clipboard(ctx context.Context, r localapi.ClipboardRequest) (localapi.ClipboardResult, error) {
	result, _, err := o.clipboard(ctx, r, false, false)
	return result, err
}

func (o *Operations) ClipboardStream(ctx context.Context, r localapi.ClipboardRequest) (localapi.ClipboardResult, *bytes.Reader, error) {
	return o.clipboard(ctx, r, true, false)
}

// ClipboardDecodedImage consumes the buffer allocated by the binary request
// decoder. It is not the general-purpose operation for a borrowed slice.
func (o *Operations) ClipboardDecodedImage(ctx context.Context, r localapi.ClipboardRequest) (localapi.ClipboardResult, error) {
	if r.Action != "SYNC" || (r.Format != "png" && r.Format != "dib") {
		return localapi.ClipboardResult{Code: "rejected"}, nil
	}
	result, _, err := o.clipboard(ctx, r, false, true)
	return result, err
}

func (o *Operations) clipboard(ctx context.Context, r localapi.ClipboardRequest, stream, ownsImage bool) (localapi.ClipboardResult, *bytes.Reader, error) {
	v := localapi.ClipboardResult{Code: "rejected"}
	if !r.Valid() || o.updates == nil {
		return v, nil, nil
	}
	if r.Action == "SHELF_OFFERS" {
		for _, offer := range o.updates.ShelfOffers() {
			if o.updateAuthorized(ctx, "", offer.Peer) {
				v.Offers = append(v.Offers, offer)
			}
		}
		v.Code = "ok"
		return v, nil, nil
	}
	if r.Action == "DISABLE" {
		if cleared, err := o.updates.ClearClipboardPeer(r.Peer); err == nil && cleared {
			v.Code = "ok"
		}
		return v, nil, nil
	}
	if !o.updateAuthorized(ctx, "", r.Peer) {
		return v, nil, nil
	}
	if strings.HasPrefix(r.Action, "LIMIT_") || strings.HasPrefix(r.Action, "ENABLE") {
		o.consentMu.Lock()
		defer o.consentMu.Unlock()
		if strings.HasPrefix(r.Action, "LIMIT_") {
			if o.localAppData != "" && o.updates.ClipboardPeer() == "" && appsettings.SetClipboardLimit(o.localAppData, r.Peer, strings.ToLower(strings.TrimPrefix(r.Action, "LIMIT_"))) == nil {
				v.Code = "ok"
			}
			return v, nil, nil
		}
		if o.localAppData != "" && !appsettings.AllowsClipboard(appsettings.ClipboardLimit(o.localAppData, r.Peer), r.Action) {
			return v, nil, nil
		}
	}
	if r.Action == "SHELF_OFFER" {
		v.Code = o.offerShelfItem(ctx, r.Peer, r.ShelfID)
		return v, nil, nil
	}
	if r.Action == "SHELF_ACCEPT" || r.Action == "SHELF_DECLINE" {
		wait, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		value, ok := o.updates.DecideShelf(wait, r.Peer, r.ShelfID, r.Action == "SHELF_ACCEPT")
		if ok && o.updateAuthorized(ctx, "", r.Peer) {
			v.Code = "ok"
			v.Value = value
		}
		return v, nil, nil
	}
	if r.Action == "SHARE_SHELF" {
		v.Code = o.shareShelfItem(ctx, r.Peer, r.ShelfID)
		return v, nil, nil
	}
	if scope := o.updates.WorkspaceDataScope; scope != nil && strings.HasPrefix(r.Action, "ENABLE") {
		permits := func(format string) bool {
			return scope(r.Peer, format, true) != "" && scope(r.Peer, format, false) != ""
		}
		if !permits("text") || (r.Action == "ENABLE" || r.Action == "ENABLE_IMAGES") && !permits("png") || r.Action == "ENABLE" && !permits("files") {
			return v, nil, nil
		}
	}
	if r.Action == "SYNC" && (o.privateShelfClipboard(r) || (r.Text != nil || r.Format != "") && o.updates.WorkspaceDataScope != nil && o.updates.WorkspaceDataScope(r.Peer, r.Format, true) == "") {
		// A local selection change must still cancel any superseded transfer.
		r.Text, r.Format, r.Data = nil, "", nil
		r.LocalChanged = true
		ownsImage = false
	}
	if ownsImage {
		if o.updates.QueueOwnedClipboardImage(ctx, r.Peer, r.Format, r.Data) == nil {
			v.Code = "ok"
		}
		return v, nil, nil
	}
	if r.Action == "ENABLE_TEXT" || r.Action == "ENABLE_IMAGES" {
		scope := "text"
		if r.Action == "ENABLE_IMAGES" {
			scope = "images"
		}
		if enabled, err := o.updates.EnableRestrictedClipboard(r.Peer, scope); err == nil && enabled {
			v.Code = "ok"
		}
		return v, nil, nil
	}
	if r.Action == "ENABLE_TEXT_SESSION" {
		if enabled, err := o.updates.EnableSessionText(r.Peer); err == nil && enabled {
			v.Code = "ok"
		}
		return v, nil, nil
	}
	if r.Action == "ENABLE" {
		if enabled, err := o.updates.EnableClipboardPeer(r.Peer); err == nil && enabled {
			v.Code = "ok"
		}
		return v, nil, nil
	}
	if r.Action == "REPORT" {
		if o.updates.ReportClipboard(r.Peer, r.Ack, r.Format, r.Report) == nil {
			v.Code = "ok"
		}
		return v, nil, nil
	}
	var local *peerupdate.ClipboardValue
	if r.Text != nil || r.Format != "" {
		local = &peerupdate.ClipboardValue{Format: r.Format, Data: r.Data}
		if r.Text != nil {
			local.Text = *r.Text
		}
	}
	var value peerupdate.ClipboardValue
	var body *bytes.Reader
	var err error
	if stream {
		value, body, err = o.updates.StreamClipboardLocalChange(ctx, r.Peer, local, r.Ack, r.LocalChanged)
	} else {
		value, err = o.updates.SyncClipboardLocalChange(ctx, r.Peer, local, r.Ack, r.LocalChanged)
	}
	if err == nil {
		v.Code = "ok"
		v.Value = value
	}
	return v, body, nil
}
