package localapi

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestDeviceFilesQueueActionsKeepPathsSeparateFromExistingActions(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "send.txt")
	peer, id := strings.Repeat("a", 64), strings.Repeat("b", 32)
	for _, test := range []struct {
		request DeviceFilesRequest
		valid   bool
	}{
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
