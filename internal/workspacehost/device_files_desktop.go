//go:build (windows || linux) && desktop

package workspacehost

import (
	"context"
	"path/filepath"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *WorkspaceService) DeviceFilesStatus() localapi.DeviceFilesResult {
	result := s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS_QUEUE"})
	if result.Code == "unavailable" {
		return s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS"})
	}
	return result
}

func (s *WorkspaceService) DeviceFilesHistory() localapi.DeviceFilesResult {
	result := s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS_QUEUE_PROGRESS"})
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

func (s *WorkspaceService) DeviceFileSend(peer, locale string) localapi.DeviceFilesResult {
	status := s.DeviceFilesStatus()
	if status.Code != "ok" {
		return status
	}
	if queue := status.Transfers.Queue; queue != nil && !queue.Unavailable {
		return s.pickQueuedFiles(peer, locale, status.Transfers)
	}

	title := "Choose a file to send"
	if locale == "ko" {
		title = "보낼 파일 선택"
	}
	return s.pickDeviceFilePath(localapi.DeviceFilesRequest{Action: "SEND", Peer: peer}, title, false)
}

func (s *WorkspaceService) pickQueuedFiles(peer, locale string, current peerupdate.FileTransfers) localapi.DeviceFilesResult {
	app := application.Get()
	if !s.live() || app == nil {
		return localapi.DeviceFilesResult{Code: "unavailable", Transfers: current}
	}
	title := "Choose files to send"
	if locale == "ko" {
		title = "보낼 파일 선택"
	}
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
	result := s.deviceFiles(localapi.DeviceFilesRequest{Action: "QUEUE_ADD", Peer: peer, Paths: paths})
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

func (s *WorkspaceService) DeviceFileQueueRemove(id string) localapi.DeviceFilesResult {
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "QUEUE_REMOVE", ID: id})
}

func (s *WorkspaceService) DeviceFileAccept(peer, id, locale string) localapi.DeviceFilesResult {
	title := "Choose where to create the Krasis Received folder"
	if locale == "ko" {
		title = "Krasis Received 폴더를 만들 위치 선택"
	}
	return s.pickDeviceFilePath(localapi.DeviceFilesRequest{Action: "ACCEPT", Peer: peer, ID: id}, title, true)
}

func (s *WorkspaceService) DeviceFileDecline(peer, id string) localapi.DeviceFilesResult {
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "DECLINE", Peer: peer, ID: id})
}

func (s *WorkspaceService) DeviceFileCancel(peer, id string) localapi.DeviceFilesResult {
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "CANCEL", Peer: peer, ID: id})
}

func (s *WorkspaceService) pickDeviceFilePath(request localapi.DeviceFilesRequest, title string, folder bool) localapi.DeviceFilesResult {
	app := application.Get()
	if !s.live() || app == nil {
		return localapi.DeviceFilesResult{Code: "unavailable"}
	}
	dialog := app.Dialog.OpenFile().CanChooseFiles(!folder).CanChooseDirectories(folder).SetTitle(title)
	if win := app.Window.Current(); win != nil {
		dialog.AttachToWindow(win)
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return localapi.DeviceFilesResult{Code: "unavailable"}
	}
	if path == "" {
		return localapi.DeviceFilesResult{Code: "cancelled"}
	}
	request.Path = path
	return s.deviceFiles(request)
}

func (s *WorkspaceService) deviceFiles(request localapi.DeviceFilesRequest) localapi.DeviceFilesResult {
	if !s.live() {
		return localapi.DeviceFilesResult{Code: "unavailable"}
	}
	timeout := 9 * time.Second
	if request.Action == "STATUS" || request.Action == "STATUS_HISTORY" || request.Action == "STATUS_PROGRESS" ||
		request.Action == "STATUS_QUEUE" || request.Action == "STATUS_QUEUE_PROGRESS" {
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
