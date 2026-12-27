//go:build (windows || linux) && desktop

package workspacehost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestOpenReceivedFileFolder(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, peerupdate.ReceivedDirectory)
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, peer, state, path, want string
		openErr                       error
		calls                         int
	}{
		{name: "saved folder", peer: "sender", state: "COMPLETED", path: folder, want: "ok", calls: 1},
		{name: "wrong peer", peer: "other", state: "COMPLETED", path: folder, want: "folder_unavailable"},
		{name: "unsuccessful transfer", peer: "sender", state: "FAILED", path: folder, want: "folder_unavailable"},
		{name: "missing folder", peer: "sender", state: "COMPLETED", path: filepath.Join(root, "deleted", peerupdate.ReceivedDirectory), want: "folder_unavailable"},
		{name: "outside receipt folder", peer: "sender", state: "COMPLETED", path: root, want: "folder_unavailable"},
		{name: "file manager failed", peer: "sender", state: "COMPLETED", path: folder, openErr: errors.New("cannot launch"), want: "folder_open_failed", calls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := peerupdate.ReceivedFile{FileTransferJob: peerupdate.FileTransferJob{ID: "transfer", Peer: "sender", State: tc.state, Directory: tc.path}}
			calls := 0
			code := openReceivedFileFolder([]peerupdate.ReceivedFile{item}, tc.peer, "transfer", func(path string) error {
				calls++
				if path != folder {
					t.Fatalf("opened %q, want %q", path, folder)
				}
				return tc.openErr
			})
			if code != tc.want || calls != tc.calls {
				t.Fatalf("got %q and %d opens, want %q and %d", code, calls, tc.want, tc.calls)
			}
		})
	}
}

func TestFolderChecksPreserveUnavailableService(t *testing.T) {
	s := &WorkspaceService{}
	if got := s.DeviceFileBatchFolder("peer", "batch", "en"); got.Code != "unavailable" || got.Path != "" {
		t.Errorf("receive folder: %+v", got)
	}
	for _, retry := range []string{"", "queue"} {
		if got := s.DeviceFolderPreview("peer", retry, "en"); got.Code != "unavailable" || got.ID != "" {
			t.Errorf("folder preview retry=%q: %+v", retry, got)
		}
	}
}

func TestRetryQueueStatusDistinguishesFailedReadsFromMissingQueue(t *testing.T) {
	for _, tc := range []struct {
		status string
		queue  *peerupdate.FileQueueView
		want   string
	}{
		{"unavailable", nil, "unavailable"},
		{"ok", &peerupdate.FileQueueView{Unavailable: true}, "queue_unavailable"},
		{"ok", nil, "stale_offer"},
		{"ok", &peerupdate.FileQueueView{}, "ok"},
	} {
		result := localapi.DeviceFilesResult{Code: tc.status, Transfers: peerupdate.FileTransfers{Queue: tc.queue}}
		if got := retryQueueStatus(result); got != tc.want {
			t.Errorf("status %q, queue %+v: got %q, want %q", tc.status, tc.queue, got, tc.want)
		}
	}
}
