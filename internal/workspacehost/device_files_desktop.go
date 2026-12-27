//go:build (windows || linux) && desktop

package workspacehost

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/securefs"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *WorkspaceService) DeviceFilesStatus() localapi.DeviceFilesResult {
	result := s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS_BATCH"})
	if result.Code == "unavailable" {
		result = s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS_QUEUE"})
	}
	if result.Code == "unavailable" {
		return s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS"})
	}
	return result
}

func (s *WorkspaceService) DeviceFilesHistory() localapi.DeviceFilesResult {
	result := s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS_BATCH_PROGRESS"})
	if result.Code == "unavailable" {
		result = s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS_QUEUE_PROGRESS"})
	}
	if result.Code == "unavailable" {
		result = s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS_PROGRESS"})
	}
	if result.Code == "unavailable" {
		result = s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS_HISTORY"})
	}
	if result.Code == "unavailable" {
		result = s.DeviceFilesStatus() // Running a g600 agent until its upgrade.
		result.Transfers.HistoryUnavailable = result.Code == "ok"
	}
	return result
}

// The renderer identifies a transfer. Only the local receipt provides a path.
func (s *WorkspaceService) DeviceFileOpenFolder(peer, id string) localapi.DeviceFilesResult {
	result := s.DeviceFilesHistory()
	if result.Code == "ok" {
		result.Code = openReceivedFileFolder(result.Transfers.History, peer, id, func(path string) error {
			return openLocalFolder(s.ctx, path)
		})
	}
	return result
}

func openReceivedFileFolder(history []peerupdate.ReceivedFile, peer, id string, open func(string) error) string {
	for _, item := range history {
		if item.Peer != peer || item.ID != id || item.State != "COMPLETED" {
			continue
		}
		path := item.Directory
		if !peerupdate.ReceivedPath(path) {
			return "folder_unavailable"
		}
		dir, err := securefs.OpenReadDirectory(path)
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, securefs.ErrUnsafePath) {
			return "folder_unavailable"
		}
		if err != nil {
			return "folder_open_failed"
		}
		defer dir.Close()
		if err := open(path); err != nil {
			return "folder_open_failed"
		}
		return "ok"
	}
	return "folder_unavailable"
}

func retryQueueStatus(status localapi.DeviceFilesResult) string {
	if status.Code != "ok" {
		return status.Code
	}
	if status.Transfers.Queue == nil {
		return "stale_offer"
	}
	if status.Transfers.Queue.Unavailable {
		return "queue_unavailable"
	}
	return "ok"
}

func (s *WorkspaceService) DeviceFileRetrySelected(targets []peerupdate.FileRetryTarget, locale string) localapi.DeviceFilesResult {
	status := s.DeviceFilesStatus()
	if code := retryQueueStatus(status); code != "ok" {
		status.Code = code
		return status
	}
	if len(status.Transfers.Queue.Others) == 0 || len(targets) == 0 || len(targets) > peerupdate.MaxQueuedFiles*peerupdate.MaxFileRecipients {
		return localapi.DeviceFilesResult{Code: "stale_offer", Transfers: status.Transfers}
	}
	return s.pickQueuedFiles(localapi.DeviceFilesRequest{Action: "QUEUE_RETRY_SELECTED", Retries: targets}, locale, status.Transfers)
}

func (s *WorkspaceService) DeviceFileRetry(peer, id, locale string) localapi.DeviceFilesResult {
	return s.pickDeviceFilePath(localapi.DeviceFilesRequest{Action: "QUEUE_RETRY", Peer: peer, ID: id}, dialogLabels(locale).file, false)
}

func (s *WorkspaceService) DeviceFileSend(peer, locale string) localapi.DeviceFilesResult {
	status := s.DeviceFilesStatus()
	if status.Code != "ok" {
		return status
	}
	if queue := status.Transfers.Queue; queue != nil && !queue.Unavailable {
		return s.pickQueuedFiles(localapi.DeviceFilesRequest{Action: "QUEUE_ADD", Peer: peer}, locale, status.Transfers)
	}

	title := dialogLabels(locale).file
	return s.pickDeviceFilePath(localapi.DeviceFilesRequest{Action: "SEND", Peer: peer}, title, false)
}

func (s *WorkspaceService) DeviceFileSendMany(peers []string, locale string) localapi.DeviceFilesResult {
	status := s.DeviceFilesStatus()
	q := status.Transfers.Queue
	if status.Code != "ok" || q == nil || q.Unavailable || len(peers) < 2 || len(peers) > q.MaxRecipients {
		return localapi.DeviceFilesResult{Code: "unavailable", Transfers: status.Transfers}
	}
	return s.pickQueuedFiles(localapi.DeviceFilesRequest{Action: "QUEUE_MULTI", Recipients: peers}, locale, status.Transfers)
}

func (s *WorkspaceService) pickQueuedFiles(request localapi.DeviceFilesRequest, locale string, current peerupdate.FileTransfers) localapi.DeviceFilesResult {
	app := application.Get()
	if !s.live() || app == nil {
		return localapi.DeviceFilesResult{Code: "unavailable", Transfers: current}
	}
	title := dialogLabels(locale).files
	dialog := app.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).SetTitle(title)
	if win := app.Window.Current(); win != nil {
		dialog.AttachToWindow(win)
	}
	paths, err := dialog.PromptForMultipleSelection()
	if err != nil {
		return localapi.DeviceFilesResult{Code: "unavailable", Transfers: current}
	}
	if len(paths) == 0 {
		return localapi.DeviceFilesResult{Code: "cancelled", Transfers: current}
	}
	if len(paths) > peerupdate.MaxQueuedFiles {
		return localapi.DeviceFilesResult{Code: "queue_full", Transfers: current}
	}
	for index, path := range paths {
		paths[index] = filepath.Clean(path)
	}
	request.Paths = paths
	result := s.deviceFiles(request)
	if result.Transfers.Queue == nil {
		result.Transfers = current
	}
	return result
}

func (s *WorkspaceService) DeviceFileQueuePause(id string) localapi.DeviceFilesResult {
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "QUEUE_PAUSE", ID: id})
}

func (s *WorkspaceService) DeviceFileQueueResume(id string) localapi.DeviceFilesResult {
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "QUEUE_RESUME", ID: id})
}

func (s *WorkspaceService) DeviceFileQueueNext(id string) localapi.DeviceFilesResult {
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "QUEUE_NEXT", ID: id})
}

func (s *WorkspaceService) DeviceFileQueueRemove(id string) localapi.DeviceFilesResult {
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "QUEUE_REMOVE", ID: id})
}

func (s *WorkspaceService) DeviceFileAccept(peer, id, locale string) localapi.DeviceFilesResult {
	title := dialogLabels(locale).received
	return s.pickDeviceFilePath(localapi.DeviceFilesRequest{Action: "ACCEPT", Peer: peer, ID: id}, title, true)
}

func (s *WorkspaceService) DeviceFileDecline(peer, id string) localapi.DeviceFilesResult {
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "DECLINE", Peer: peer, ID: id})
}

func (s *WorkspaceService) DeviceFileCancel(peer, id string) localapi.DeviceFilesResult {
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "CANCEL", Peer: peer, ID: id})
}

func (s *WorkspaceService) pickDeviceFilePath(request localapi.DeviceFilesRequest, title string, folder bool) localapi.DeviceFilesResult {
	path, code := s.pickFilePath(title, folder)
	if code != "ok" {
		return localapi.DeviceFilesResult{Code: code}
	}
	request.Path = path
	return s.deviceFiles(request)
}

func (s *WorkspaceService) pickFilePath(title string, folder bool) (string, string) {
	app := application.Get()
	if !s.live() || app == nil {
		return "", "unavailable"
	}
	dialog := app.Dialog.OpenFile().CanChooseFiles(!folder).CanChooseDirectories(folder).SetTitle(title)
	if win := app.Window.Current(); win != nil {
		dialog.AttachToWindow(win)
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return "", "unavailable"
	}
	if path == "" {
		return "", "cancelled"
	}
	return path, "ok"
}

type batchFolderSelection struct {
	outgoing       peerupdate.FolderSelection
	target         string
	mu             sync.Mutex
	peer, id, path string
}

type BatchFolderResult struct {
	Code string `json:"code"`
	Path string `json:"path,omitempty"`
}

// Keep the native picker result scoped to the reviewed peer and batch.
func (s *WorkspaceService) DeviceFileBatchFolder(peer, id, locale string) BatchFolderResult {
	status := s.DeviceFilesStatus()
	if status.Code != "ok" {
		return BatchFolderResult{Code: status.Code}
	}
	batch := status.Transfers.Batch
	if batch == nil || batch.Peer != peer || batch.ID != id || batch.State != "WAITING" {
		return BatchFolderResult{Code: "stale_offer"}
	}
	title := dialogLabels(locale).destination
	path, code := s.pickFilePath(title, true)
	if code != "ok" {
		return BatchFolderResult{Code: code}
	}
	selection := &s.fileBatchFolder
	selection.mu.Lock()
	selection.peer, selection.id, selection.path = peer, id, path
	selection.mu.Unlock()
	return BatchFolderResult{Code: "ok", Path: filepath.Join(path, peerupdate.ReceivedDirectory)}
}

func (s *WorkspaceService) DeviceFileBatchAccept(peer, id string) localapi.DeviceFilesResult {
	return s.acceptBatch(peer, id, "BATCH_ACCEPT")
}
func (s *WorkspaceService) DeviceFileBatchCopy(peer, id string) localapi.DeviceFilesResult {
	return s.acceptBatch(peer, id, "BATCH_COPY")
}
func (s *WorkspaceService) acceptBatch(peer, id, action string) localapi.DeviceFilesResult {
	selection := &s.fileBatchFolder
	selection.mu.Lock()
	if peer == "" || id == "" || selection.peer != peer || selection.id != id {
		selection.mu.Unlock()
		return localapi.DeviceFilesResult{Code: "stale_offer"}
	}
	path := selection.path
	selection.mu.Unlock()
	result := s.deviceFiles(localapi.DeviceFilesRequest{Action: action, Peer: peer, ID: id, Path: path})
	if result.Code != "folder_exists" {
		selection.mu.Lock()
		if selection.peer == peer && selection.id == id && selection.path == path {
			selection.peer, selection.id, selection.path = "", "", ""
		}
		selection.mu.Unlock()
	}
	return result
}

func (s *WorkspaceService) DeviceFileBatchDecline(peer, id string) localapi.DeviceFilesResult {
	selection := &s.fileBatchFolder
	selection.mu.Lock()
	if selection.peer == peer && selection.id == id {
		selection.peer, selection.id, selection.path = "", "", ""
	}
	selection.mu.Unlock()
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "BATCH_DECLINE", Peer: peer, ID: id})
}

func (s *WorkspaceService) deviceFiles(request localapi.DeviceFilesRequest) localapi.DeviceFilesResult {
	if !s.live() {
		return localapi.DeviceFilesResult{Code: "unavailable"}
	}
	timeout := 9 * time.Second
	if request.Action == "STATUS" || request.Action == "STATUS_HISTORY" || request.Action == "STATUS_PROGRESS" ||
		request.Action == "STATUS_QUEUE" || request.Action == "STATUS_QUEUE_PROGRESS" ||
		request.Action == "STATUS_BATCH" || request.Action == "STATUS_BATCH_PROGRESS" {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	client, err := localapi.OpenClient(s.control)
	if err == nil {
		var result localapi.DeviceFilesResult
		result, err = client.DeviceFiles(ctx, request)
		if err == nil {
			return result
		}
	}
	return localapi.DeviceFilesResult{Code: "unavailable"}
}

func (s *WorkspaceService) DeviceFileLimits(peer string) bool {
	return s.deviceFileLimits(peer) == "extended"
}

func (s *WorkspaceService) deviceFileLimits(peer string) string {
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "LIMITS", Peer: peer}).Code
}

func (s *WorkspaceService) DeviceFolderPreview(peer, retryID, locale string) peerupdate.FolderSelection {
	if code := s.deviceFileLimits(peer); code != "extended" {
		if code == "legacy" {
			return peerupdate.FolderSelection{Code: "large_required"}
		}
		return peerupdate.FolderSelection{Code: "unavailable"}
	}
	var retry *peerupdate.FileQueueView
	if retryID != "" {
		status := s.DeviceFilesStatus()
		if code := retryQueueStatus(status); code != "ok" {
			return peerupdate.FolderSelection{Code: code}
		}
		retry = status.Transfers.Queue
		if retry.ID != retryID || retry.Peer != peer {
			return peerupdate.FolderSelection{Code: "stale_offer"}
		}
	}
	title := dialogLabels(locale).folder
	path, code := s.pickFilePath(title, true)
	if code != "ok" {
		return peerupdate.FolderSelection{Code: code}
	}
	selection := peerupdate.PreviewFolder(path, retry)
	b := &s.fileBatchFolder
	b.mu.Lock()
	b.outgoing, b.target = selection, peer
	b.mu.Unlock()
	return selection
}

func (s *WorkspaceService) DeviceFolderSend(peer, id string) localapi.DeviceFilesResult {
	b := &s.fileBatchFolder
	b.mu.Lock()
	if id == "" || id != b.outgoing.ID || peer != b.target {
		b.mu.Unlock()
		return localapi.DeviceFilesResult{Code: "stale_offer"}
	}
	selection := b.outgoing
	b.outgoing = peerupdate.FolderSelection{}
	b.mu.Unlock()
	root, paths, ok := selection.Confirm()
	if !ok {
		return localapi.DeviceFilesResult{Code: "source_changed"}
	}
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "QUEUE_FOLDER", Peer: peer, Path: root, Paths: paths})
}
