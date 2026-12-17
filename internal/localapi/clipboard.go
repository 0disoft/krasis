package localapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/0disoft/krasis/internal/peerupdate"
)

const maxClipboardJSONBytes = ((peerupdate.MaxClipboardFileBytes + 2) / 3 * 4) + 4096
const clipboardRequestTimeout = 60 * time.Second
const clipboardPath = "/v1/clipboard"
const clipboardBinaryPath = "/v1/clipboard/binary"

type ClipboardRequest struct {
	ShelfID      string  `json:"shelfId,omitempty"`
	LocalChanged bool    `json:"localChanged,omitempty"`
	Report       string  `json:"report,omitempty"`
	Action       string  `json:"action"`
	Peer         string  `json:"peer"`
	Text         *string `json:"text,omitempty"`
	Format       string  `json:"format,omitempty"`
	Data         []byte  `json:"data,omitempty"`
	Ack          string  `json:"ack,omitempty"`
}
type ClipboardResult struct {
	Offers []peerupdate.ShelfPending `json:"offers,omitempty"`
	Code   string                    `json:"code"`
	Value  peerupdate.ClipboardValue `json:"value"`
}

func (r ClipboardRequest) Valid() bool {
	if r.LocalChanged && (r.Action != "SYNC" || r.Ack != "") {
		return false
	}
	if r.Action == "SHELF_OFFERS" {
		return r.Peer == "" && r.ShelfID == "" && r.Text == nil && r.Data == nil && r.Format == "" && r.Ack == "" && r.Report == ""
	}
	if !validFingerprint(r.Peer) {
		return false
	}
	if r.Action == "SHARE_SHELF" || r.Action == "SHELF_OFFER" || r.Action == "SHELF_ACCEPT" || r.Action == "SHELF_DECLINE" {
		return validPairingID(r.ShelfID) && r.Text == nil && r.Data == nil && r.Format == "" && r.Ack == "" && r.Report == ""
	}
	if r.ShelfID != "" {
		return false
	}
	if r.Action == "REPORT" {
		if r.Text != nil || len(r.Data) != 0 || !peerupdate.ValidClipboardReportFormat(r.Format) {
			return false
		}
		if r.Report == "apply_failed" {
			return validPairingID(r.Ack)
		}
		return r.Ack == "" && (r.Report == "preparing" || r.Report == "prepare_failed" || r.Report == "size_limit" || r.Report == "item_limit" || r.Report == "clipboard_changed")
	}
	if r.Report != "" {
		return false
	}
	if r.Action == "LIMIT_TEXT" || r.Action == "LIMIT_IMAGES" || r.Action == "LIMIT_ALL" || r.Action == "ENABLE_TEXT" || r.Action == "ENABLE_IMAGES" || r.Action == "ENABLE_TEXT_SESSION" || r.Action == "ENABLE" || r.Action == "DISABLE" {
		return r.Text == nil && r.Format == "" && len(r.Data) == 0 && r.Ack == ""
	}
	if r.Action != "SYNC" || (r.Ack != "" && !validPairingID(r.Ack)) {
		return false
	}
	if r.Format == "" {
		return len(r.Data) == 0 && (r.Text == nil || len(*r.Text) <= peerupdate.MaxClipboardBytes)
	}
	return r.Text == nil && peerupdate.ValidClipboardPayload(r.Format, r.Data)
}
func (c *Client) Clipboard(ctx context.Context, r ClipboardRequest) (ClipboardResult, error) {
	if c == nil || c.http == nil || c.credentials.Token == "" {
		return ClipboardResult{}, ErrUnavailable
	}
	client := *c
	client.http = new(http.Client)
	*client.http = *c.http
	client.http.Timeout = clipboardRequestTimeout

	if r.Action == "SYNC" && len(r.Data) != 0 && r.Text == nil && len(r.Data) <= peerupdate.ClipboardMediaLimit(r.Format) {
		metadata := r
		metadata.Data = nil
		header, err := encodeClipboardBinaryHeader(metadata)
		if err != nil {
			return ClipboardResult{}, &requestError{ErrProtocol, "encode clipboard request", err}
		}
		result, err := client.clipboardRequest(ctx, clipboardBinaryPath, clipboardBinaryType,
			io.MultiReader(bytes.NewReader(header), bytes.NewReader(r.Data)), int64(len(header)+len(r.Data)))
		// Only an older agent's unknown-route response permits a retry. An
		// ambiguous failure might already have changed clipboard state.
		if !errors.Is(err, ErrNotFound) {
			return result, err
		}
	}
	body, err := json.Marshal(r)
	if err != nil {
		return ClipboardResult{}, &requestError{ErrProtocol, "encode clipboard request", err}
	}
	return client.clipboardRequest(ctx, clipboardPath, "application/json", bytes.NewReader(body), int64(len(body)))
}

func (c *Client) clipboardRequest(ctx context.Context, path, contentType string, body io.Reader, length int64) (ClipboardResult, error) {
	var result ClipboardResult
	request, err := c.newRequest(ctx, http.MethodPost, path, body)
	if err != nil {
		return result, err
	}
	request.ContentLength = length
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Accept", clipboardAccept)
	if path == clipboardBinaryPath {
		request.Header.Set("Expect", "100-continue")
	}
	response, err := c.sendRequest(request)
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	responseType := response.Header.Get("Content-Type")
	if responseType != clipboardBinaryType && !strings.HasPrefix(responseType, "application/json") {
		return result, fmt.Errorf("%w: unexpected content type", ErrProtocol)
	}
	if err := responseStatus(response.StatusCode); err != nil {
		return result, err
	}
	if responseType != clipboardBinaryType {
		err := decodeResponse(response.Body, &result, maxClipboardJSONBytes)
		return result, err
	}
	bodyReader := &responseReadObserver{source: response.Body}
	result.Value.Data, err = decodeClipboardBinary(bodyReader, response.ContentLength, &result, func() string {
		if result.Value.Text != "" || len(result.Value.Data) != 0 {
			return ""
		}
		return result.Value.Format
	})
	if bodyReader.err != nil {
		return ClipboardResult{}, &requestError{ErrTransport, "read clipboard response", bodyReader.err}
	}
	if err != nil {
		return ClipboardResult{}, &requestError{ErrProtocol, "decode clipboard response", err}
	}
	return result, nil
}
func (h *handler) clipboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w)
		return
	}
	deadline := time.Now().Add(clipboardRequestTimeout)
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(deadline)
	_ = controller.SetWriteDeadline(deadline)
	var req ClipboardRequest
	var err error
	if r.URL.Path == clipboardBinaryPath {
		if r.Header.Get("Content-Type") != clipboardBinaryType {
			writeJSON(w, 400, ClipboardResult{Code: "invalid_request"})
			return
		}
		req.Data, err = decodeClipboardBinary(r.Body, r.ContentLength, &req, func() string {
			if req.Action != "SYNC" || req.Text != nil || len(req.Data) != 0 {
				return ""
			}
			return req.Format
		})
	} else {
		err = decodeClipboardRequest(r.Body, &req)
	}
	if err != nil || !req.Valid() {
		writeJSON(w, 400, ClipboardResult{Code: "invalid_request"})
		return
	}
	op, ok := h.operations.(interface {
		Clipboard(context.Context, ClipboardRequest) (ClipboardResult, error)
	})
	if !ok {
		writeJSON(w, 200, ClipboardResult{Code: "unsupported"})
		return
	}
	var result ClipboardResult
	var body *bytes.Reader
	acceptBinary := r.Header.Get("Accept") == clipboardAccept
	// The binary decoder just allocated the image bytes. Only this route can
	// surrender that buffer. Ordinary operations still borrow their input.
	if receiver, ok := h.operations.(interface {
		ClipboardDecodedImage(context.Context, ClipboardRequest) (ClipboardResult, error)
	}); ok && r.URL.Path == clipboardBinaryPath && (req.Format == "png" || req.Format == "dib") {
		result, err = receiver.ClipboardDecodedImage(r.Context(), req)
	} else if streamer, ok := h.operations.(interface {
		ClipboardStream(context.Context, ClipboardRequest) (ClipboardResult, *bytes.Reader, error)
	}); acceptBinary && ok {
		result, body, err = streamer.ClipboardStream(r.Context(), req)
	} else {
		result, err = op.Clipboard(r.Context(), req)
	}
	if err != nil {
		writeInternalFailure(w)
		return
	}
	if body == nil && acceptBinary &&
		result.Value.Text == "" && len(result.Value.Data) != 0 && len(result.Value.Data) <= peerupdate.ClipboardMediaLimit(result.Value.Format) {
		body = bytes.NewReader(result.Value.Data)
		result.Value.Data = nil
	}
	if body != nil {
		if result.Value.Text != "" || len(result.Value.Data) != 0 || body.Len() == 0 || body.Len() > peerupdate.ClipboardMediaLimit(result.Value.Format) {
			writeInternalFailure(w)
			return
		}
		header, err := encodeClipboardBinaryHeader(result)
		if err != nil {
			writeInternalFailure(w)
			return
		}
		writeClipboardBinary(w, header, body)
		return
	}
	writeJSON(w, 200, result)
}

func decodeClipboardRequest(r io.Reader, value *ClipboardRequest) error {
	// JSON may encode each text byte as six bytes (for example '<' as \u003c).
	// Decode directly from the bounded stream instead of retaining a second
	// full JSON buffer in addition to the decoder and decoded base64 payload.
	limited := &io.LimitedReader{R: r, N: maxClipboardJSONBytes + 1}
	d := json.NewDecoder(limited)
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return errors.Join(errors.New("trailing clipboard request"), err)
	}
	// EOF from LimitedReader alone does not prove the body fit. The extra
	// sentinel byte also counts when it is only trailing JSON whitespace.
	if limited.N == 0 {
		return errors.New("clipboard request too large")
	}
	return nil
}
