package localapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestDeviceFilesQueueActionsKeepPathsSeparateFromExistingActions(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "send.txt")
	peer, id := strings.Repeat("a", 64), strings.Repeat("b", 32)
	target := peerupdate.FileRetryTarget{Queue: strings.Repeat("c", 32), Peer: peer, ID: id}
	for _, test := range []struct {
		request DeviceFilesRequest
		valid   bool
	}{
		{DeviceFilesRequest{Action: "QUEUE_RETRY_SELECTED", Retries: []peerupdate.FileRetryTarget{target}, Paths: []string{path}}, true},
		{DeviceFilesRequest{Action: "QUEUE_RETRY_SELECTED", Retries: []peerupdate.FileRetryTarget{target, target}, Paths: []string{path}}, false},
		{DeviceFilesRequest{Action: "QUEUE_RETRY_SELECTED", Retries: []peerupdate.FileRetryTarget{target}, Paths: []string{"relative"}}, false},
		{DeviceFilesRequest{Action: "QUEUE_RETRY_SELECTED", Retries: []peerupdate.FileRetryTarget{{Peer: peer, ID: id}}, Paths: []string{path}}, false},
		{DeviceFilesRequest{Action: "QUEUE_ADD", Retries: []peerupdate.FileRetryTarget{target}, Peer: peer, Paths: []string{path}}, false},
		{DeviceFilesRequest{Action: "LIMITS", Peer: peer}, true},
		{DeviceFilesRequest{Action: "LIMITS", Peer: peer, Path: path}, false},
		{DeviceFilesRequest{Action: "QUEUE_FOLDER", Peer: peer, Path: base, Paths: []string{path}}, true},
		{DeviceFilesRequest{Action: "QUEUE_FOLDER", Peer: peer, Path: "relative", Paths: []string{path}}, false},
		{DeviceFilesRequest{Action: "QUEUE_FOLDER", Peer: peer, Path: base}, false},
		{DeviceFilesRequest{Action: "BATCH_COPY", Peer: peer, ID: id, Path: base}, true},
		{DeviceFilesRequest{Action: "BATCH_COPY", Peer: peer, Path: base}, false},
		{DeviceFilesRequest{Action: "SEND", Peer: peer, Path: path}, true},
		{DeviceFilesRequest{Action: "SEND", Peer: peer, Path: path, Paths: []string{path}}, false},
		{DeviceFilesRequest{Action: "STATUS", Paths: []string{}}, false},
		{DeviceFilesRequest{Action: "STATUS_QUEUE"}, true},
		{DeviceFilesRequest{Action: "STATUS_BATCH_PROGRESS"}, true},
		{DeviceFilesRequest{Action: "STATUS_BATCH", ID: id}, false},
		{DeviceFilesRequest{Action: "BATCH_ACCEPT", Peer: peer, ID: id, Path: path}, true},
		{DeviceFilesRequest{Action: "BATCH_ACCEPT", Peer: peer, ID: id}, false},
		{DeviceFilesRequest{Action: "BATCH_DECLINE", Peer: peer, ID: id}, true},
		{DeviceFilesRequest{Action: "STATUS_QUEUE_PROGRESS", Peer: peer}, false},
		{DeviceFilesRequest{Action: "QUEUE_ADD", Peer: peer, Paths: []string{path}}, true},
		{DeviceFilesRequest{Action: "QUEUE_ADD", Peer: peer, Paths: []string{"relative.txt"}}, false},
		{DeviceFilesRequest{Action: "QUEUE_ADD", Peer: peer, Paths: make([]string, peerupdate.MaxQueuedFiles+1)}, false},
		{DeviceFilesRequest{Action: "QUEUE_ADD", Peer: peer, Path: path, Paths: []string{path}}, false},
		{DeviceFilesRequest{Action: "QUEUE_ADD", Peer: peer, ID: id, Paths: []string{path}}, false},
		{DeviceFilesRequest{Action: "QUEUE_PAUSE", ID: id}, true},
		{DeviceFilesRequest{Action: "QUEUE_RESUME", ID: id}, true},
		{DeviceFilesRequest{Action: "QUEUE_REMOVE", ID: id}, true},
		{DeviceFilesRequest{Action: "QUEUE_PAUSE"}, false},
		{DeviceFilesRequest{Action: "QUEUE_REMOVE", ID: id, Peer: peer}, false},
		{DeviceFilesRequest{Action: "QUEUE_REMOVE", ID: id, Path: path}, false},
	} {
		if got := test.request.valid(); got != test.valid {
			t.Errorf("%+v valid=%v, want %v", test.request, got, test.valid)
		}
	}
}

func TestMultiRecipientRequestIsExplicit(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	r := DeviceFilesRequest{Action: "QUEUE_MULTI", Recipients: []string{a, b}, Paths: []string{filepath.Join(t.TempDir(), "one")}}
	if !r.valid() {
		t.Fatal("valid selection rejected")
	}
	for _, targets := range [][]string{nil, {a}, {a, a}, {a, "bad"}, {a, b, a, b, a}} {
		bad := r
		bad.Recipients = targets
		if bad.valid() {
			t.Fatal("invalid targets", targets)
		}
	}
	r.Peer = a
	if r.valid() {
		t.Fatal("ambiguous selection")
	}
	r.Action = "QUEUE_ADD"
	if r.valid() {
		t.Fatal("legacy request accepted multiple targets")
	}
}

type recipientViewOperations struct{ Operations }

func (recipientViewOperations) DeviceFiles(context.Context, DeviceFilesRequest) DeviceFilesResult {
	return DeviceFilesResult{Code: "ok", Transfers: peerupdate.FileTransfers{Queue: &peerupdate.FileQueueView{
		Peer: strings.Repeat("a", 64), MaxRecipients: 4, Others: []peerupdate.FileDestination{{Peer: strings.Repeat("b", 64)}},
	}}}
}

func TestMultiRecipientLegacyView(t *testing.T) {
	h := handler{operations: recipientViewOperations{}}
	for _, modern := range []bool{false, true} {
		r := httptest.NewRequest("POST", deviceFilesPath, strings.NewReader(`{"action":"STATUS_QUEUE"}`))
		if modern {
			r.Header.Set(recipientsHeader, "1")
		}
		w := httptest.NewRecorder()
		h.deviceFiles(w, r)
		var result DeviceFilesResult
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Transfers.Queue == nil {
			t.Fatal(w.Body.String(), err)
		}
		q := result.Transfers.Queue
		if q.Peer != strings.Repeat("a", 64) || modern != (q.MaxRecipients == 4) || modern != (len(q.Others) == 1) {
			t.Fatal(q)
		}
		if !modern && strings.Contains(w.Body.String(), "others") {
			t.Fatal("legacy response changed")
		}
	}
}

func TestDeviceFilesRejectsLossyPathsBeforeSending(t *testing.T) {
	base := t.TempDir()
	bad := filepath.Join(base, "parent\xff", "file.txt")
	good := filepath.Join(base, "parent�", "file.txt")
	peer, id := strings.Repeat("a", 64), strings.Repeat("b", 32)
	// An unconnected client returns ErrUnavailable if a request reaches transport.
	client := &Client{}
	for _, test := range []struct {
		request DeviceFilesRequest
		want    string
	}{
		{DeviceFilesRequest{Action: "SEND", Peer: peer, Path: bad}, "invalid_file"},
		{DeviceFilesRequest{Action: "QUEUE_RETRY", Peer: peer, ID: id, Path: bad}, "invalid_file"},
		{DeviceFilesRequest{Action: "QUEUE_ADD", Peer: peer, Paths: []string{good, bad}}, "invalid_file"},
		{DeviceFilesRequest{Action: "QUEUE_MULTI", Recipients: []string{peer, strings.Repeat("c", 64)}, Paths: []string{bad}}, "invalid_file"},
		{DeviceFilesRequest{Action: "QUEUE_FOLDER", Peer: peer, Path: filepath.Dir(bad), Paths: []string{bad}}, "invalid_file"},
		{DeviceFilesRequest{Action: "ACCEPT", Peer: peer, ID: id, Path: filepath.Dir(bad)}, "unsafe_folder"},
		{DeviceFilesRequest{Action: "BATCH_ACCEPT", Peer: peer, ID: id, Path: filepath.Dir(bad)}, "unsafe_folder"},
		{DeviceFilesRequest{Action: "BATCH_COPY", Peer: peer, ID: id, Path: filepath.Dir(bad)}, "unsafe_folder"},
	} {
		got, err := client.DeviceFiles(context.Background(), test.request)
		if err != nil || got.Code != test.want {
			t.Errorf("%s: got %q, %v; want %q", test.request.Action, got.Code, err, test.want)
		}
	}
	if _, err := client.DeviceFiles(context.Background(), DeviceFilesRequest{Action: "SEND", Peer: peer, Path: good}); err != ErrUnavailable {
		t.Fatalf("literal replacement character must reach transport: %v", err)
	}
}
