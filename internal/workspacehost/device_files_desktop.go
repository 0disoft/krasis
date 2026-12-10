//go:build (windows || linux) && desktop

package workspacehost

import (
	"context"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *WorkspaceService) DeviceFilesStatus() localapi.DeviceFilesResult {
	return s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS"})
}

func (s *WorkspaceService) DeviceFilesHistory() localapi.DeviceFilesResult {
	result := s.deviceFiles(localapi.DeviceFilesRequest{Action: "STATUS_PROGRESS"})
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
	title := "Choose a file to send"
	if locale == "ko" {
		title = "보낼 파일 선택"
	}
	return s.pickDeviceFilePath(localapi.DeviceFilesRequest{Action: "SEND", Peer: peer}, title, false)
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
	if request.Action == "STATUS" || request.Action == "STATUS_HISTORY" || request.Action == "STATUS_PROGRESS" {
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
