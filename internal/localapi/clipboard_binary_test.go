package localapi

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/0disoft/krasis/internal/peerupdate"
)

type clipboardEchoOperations struct {
	stubOperations
	value peerupdate.ClipboardValue
	want  ClipboardRequest
}

type clipboardStreamOperations struct {
	*clipboardEchoOperations
	streamed int
}

type clipboardDecodedImageOperations struct {
	*clipboardEchoOperations
	owned atomic.Int32
}

func (o *clipboardDecodedImageOperations) ClipboardDecodedImage(ctx context.Context, r ClipboardRequest) (ClipboardResult, error) {
	o.owned.Add(1)
	return o.Clipboard(ctx, r)
}

func (o *clipboardStreamOperations) ClipboardStream(ctx context.Context, r ClipboardRequest) (ClipboardResult, *bytes.Reader, error) {
	o.streamed++
	result, err := o.Clipboard(ctx, r)
	body := bytes.NewReader(result.Value.Data)
	result.Value.Data = nil
	return result, body, err
}

func (o *clipboardEchoOperations) Clipboard(_ context.Context, r ClipboardRequest) (ClipboardResult, error) {
	if r.Action != o.want.Action || r.Peer != o.want.Peer || r.LocalChanged != o.want.LocalChanged ||
		r.Format != o.want.Format || !bytes.Equal(r.Data, o.want.Data) {
		return ClipboardResult{Code: "unexpected_request"}, nil
	}
	value := o.value
	if len(r.Data) != 0 {
		value.Format, value.Data = r.Format, r.Data
	}
	return ClipboardResult{Code: "ok", Value: value}, nil
}

func TestClipboardBinaryTransport(t *testing.T) {
	peer := strings.Repeat("a", 64)
	data := make([]byte, 44)
	binary.LittleEndian.PutUint32(data, 40)
	binary.LittleEndian.PutUint32(data[4:], 1)
	binary.LittleEndian.PutUint32(data[8:], 1)
	binary.LittleEndian.PutUint16(data[12:], 1)
	binary.LittleEndian.PutUint16(data[14:], 32)
	copy(data[40:], []byte{1, 2, 3, 255})
	upload := ClipboardRequest{Action: "SYNC", Peer: peer, Format: "dib", Data: data, LocalChanged: true}
	poll := ClipboardRequest{Action: "SYNC", Peer: peer}
	for _, tc := range []struct {
		name          string
		request       ClipboardRequest
		legacyAgent   bool
		badToken      bool
		failedUpload  bool
		paths         []string
		responseTypes []string
		expectedError error
	}{
		{"upload", upload, false, false, false, []string{clipboardBinaryPath}, []string{clipboardBinaryType}, nil},
		{"download", poll, false, false, false, []string{clipboardPath}, []string{clipboardBinaryType}, nil},
		{"streamed download", poll, false, false, false, []string{clipboardPath}, []string{clipboardBinaryType}, nil},
		{"old agent", upload, true, false, false, []string{clipboardBinaryPath, clipboardPath}, []string{"application/json", "application/json"}, nil},
		{"unauthenticated", upload, false, true, false, []string{clipboardBinaryPath}, []string{"application/json"}, ErrAuthentication},
		{"no retry on failure", upload, false, false, true, []string{clipboardBinaryPath}, []string{"application/json"}, ErrProtocol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			echo := &clipboardEchoOperations{want: tc.request, value: peerupdate.ClipboardValue{
				ID: strings.Repeat("b", 32), Format: "dib", Data: data,
			}}
			owned := &clipboardDecodedImageOperations{clipboardEchoOperations: echo}
			h := &handler{token: peer, operations: owned}
			var streamer *clipboardStreamOperations
			if tc.name == "streamed download" {
				streamer = &clipboardStreamOperations{clipboardEchoOperations: echo}
				h.operations = streamer
			}
			var paths, responseTypes []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.legacyAgent {
					r.Header.Del("Accept")
				}
				if tc.legacyAgent && r.URL.Path == clipboardBinaryPath {
					w.Header().Set("Content-Type", "application/json")
					writeJSON(w, http.StatusNotFound, OperationResult{Code: "not_found"})
					return
				}
				if tc.failedUpload {
					w.Header().Set("Content-Type", "application/json")
					writeInternalFailure(w)
					return
				}
				h.ServeHTTP(w, r)
			}))
			defer server.Close()
			token := peer
			if tc.badToken {
				token = strings.Repeat("c", 64)
			}
			client := &Client{credentials: ClientCredentials{
				Endpoint: Endpoint{Address: server.Listener.Addr().String()}, Token: token,
			}, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				paths = append(paths, r.URL.Path)
				response, err := server.Client().Transport.RoundTrip(r)
				if err == nil {
					responseTypes = append(responseTypes, response.Header.Get("Content-Type"))
				}
				return response, err
			})}}
			result, err := client.Clipboard(context.Background(), tc.request)
			if !errors.Is(err, tc.expectedError) {
				t.Fatalf("clipboard: %v, want %v", err, tc.expectedError)
			}
			if err == nil && (result.Code != "ok" || result.Value.Format != "dib" ||
				result.Value.ID != strings.Repeat("b", 32) || !bytes.Equal(result.Value.Data, data)) {
				t.Fatalf("unexpected result: %+v", result)
			}
			if strings.Join(paths, ",") != strings.Join(tc.paths, ",") ||
				strings.Join(responseTypes, ",") != strings.Join(tc.responseTypes, ",") {
				t.Fatalf("paths %v, response types %v", paths, responseTypes)
			}
			if tc.name == "download" || streamer != nil {
				var old ClipboardResult
				if err := client.requestHeadersLimit(context.Background(), http.MethodPost, clipboardPath, poll, &old, nil, maxClipboardJSONBytes); err != nil ||
					!bytes.Equal(old.Value.Data, data) || responseTypes[len(responseTypes)-1] != "application/json" {
					t.Fatalf("old client response: %+v, %v", old, err)
				}
			}
			if streamer != nil && streamer.streamed != 1 {
				t.Fatalf("stream must be used only for the binary response: %d calls", streamer.streamed)
			}
			var wantOwned int32
			if tc.name == "upload" {
				wantOwned = 1
			}
			if got := owned.owned.Load(); got != wantOwned {
				t.Fatalf("ownership must be handed off only on an authenticated binary image upload: %d calls, want %d", got, wantOwned)
			}
		})
	}
}

func TestClipboardBinaryFrameValidation(t *testing.T) {
	for _, tc := range []struct {
		name, metadata, payload string
		lengthAdjustment        int64
	}{
		{"unknown field", `{"format":"files","extra":true}`, "data", 0},
		{"trailing JSON", `{"format":"files"}{}`, "data", 0},
		{"empty data", `{"format":"files"}`, "", 0},
		{"oversized metadata", strings.Repeat(" ", maxClipboardMetadataBytes+1), "data", 0},
		{"wrong format", `{"format":"text"}`, "data", 0},
		{"truncated data", `{"format":"files"}`, "data", 1},
		{"extra data", `{"format":"files"}`, "data", -1},
		{"over image limit", `{"format":"png"}`, "data", peerupdate.MaxClipboardImageBytes},
		{"over file limit", `{"format":"files"}`, "data", peerupdate.MaxClipboardFileBytes},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := binary.BigEndian.AppendUint32(nil, uint32(len(tc.metadata)))
			frame = append(frame, tc.metadata...)
			frame = append(frame, tc.payload...)
			var req ClipboardRequest
			if _, err := decodeClipboardBinary(bytes.NewReader(frame), int64(len(frame))+tc.lengthAdjustment, &req, func() string { return req.Format }); err == nil {
				t.Fatal("accepted malformed clipboard frame")
			}
		})
	}
}

func BenchmarkDecodeClipboardBinaryRequest8MiB(b *testing.B) {
	raw := make([]byte, 8<<20)
	header, err := encodeClipboardBinaryHeader(ClipboardRequest{Action: "SYNC", Peer: strings.Repeat("a", 64), Format: "files"})
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	for b.Loop() {
		var req ClipboardRequest
		frame := io.MultiReader(bytes.NewReader(header), bytes.NewReader(raw))
		data, err := decodeClipboardBinary(frame, int64(len(header)+len(raw)), &req, func() string { return req.Format })
		if err != nil || len(data) != len(raw) {
			b.Fatal("decode clipboard frame", err)
		}
	}
}

func BenchmarkClipboardBinaryResponse8MiB(b *testing.B) {
	raw := make([]byte, 8<<20)
	header, err := encodeClipboardBinaryHeader(ClipboardResult{Code: "ok", Value: peerupdate.ClipboardValue{Format: "files"}})
	if err != nil {
		b.Fatal(err)
	}
	client := &Client{
		credentials: ClientCredentials{Endpoint: Endpoint{Address: "127.0.0.1:1"}, Token: "test-only"},
		http: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK,
				Header:        http.Header{"Content-Type": {clipboardBinaryType}},
				ContentLength: int64(len(header) + len(raw)),
				Body:          io.NopCloser(io.MultiReader(bytes.NewReader(header), bytes.NewReader(raw)))}, nil
		})},
	}
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	for b.Loop() {
		result, err := client.clipboardRequest(context.Background(), clipboardPath, "application/json", nil, 0)
		if err != nil || len(result.Value.Data) != len(raw) {
			b.Fatal("decode clipboard frame", err)
		}
	}
}
