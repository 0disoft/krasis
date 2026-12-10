package residentagent

import (
	"context"

	"github.com/0disoft/krasis/internal/localapi"
)

func (o *Operations) DeviceFiles(ctx context.Context, request localapi.DeviceFilesRequest) localapi.DeviceFilesResult {
	result := localapi.DeviceFilesResult{Code: "unavailable"}
	if o.updates == nil {
		if request.Action == "MAINTENANCE" {
			result.Code = "ok"
		}
		return result
	}
	switch request.Action {
	case "MAINTENANCE":
		result.Code = "busy"
		if o.updates.FilesReadyForMaintenance() {
			result.Code = "ok"
		}
		return result
	case "STATUS_PROGRESS":
		return localapi.DeviceFilesResult{Code: "ok", Transfers: o.updates.FileTransfersWithProgress()}
	case "STATUS_HISTORY":
		return localapi.DeviceFilesResult{Code: "ok", Transfers: o.updates.FileTransfersWithHistory()}
	}
	if request.Action == "STATUS" {
		result.Code = "ok"
	} else {
		authorized := func() bool { return o.updateAuthorized(ctx, "", request.Peer) }
		if !authorized() {
			return result
		}
		switch request.Action {
		case "SEND":
			result.Code = o.updates.OfferFile(ctx, request.Peer, request.Path, authorized)
		case "ACCEPT", "DECLINE", "CANCEL":
			result.Code = o.updates.DecideFile(request.Peer, request.ID, request.Action, request.Path, authorized)
		}
	}
	result.Transfers = o.updates.FileTransfers()
	return result
}
