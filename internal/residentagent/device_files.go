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
	case "STATUS_BATCH", "STATUS_BATCH_PROGRESS":
		return localapi.DeviceFilesResult{Code: "ok", Transfers: o.updates.FileTransfersWithBatch(request.Action == "STATUS_BATCH_PROGRESS")}
	case "STATUS_QUEUE", "STATUS_QUEUE_PROGRESS":
		return localapi.DeviceFilesResult{Code: "ok", Transfers: o.updates.FileTransfersWithQueue(request.Action == "STATUS_QUEUE_PROGRESS")}
	case "QUEUE_RETRY_SELECTED":
		code, skipped := o.updates.RetrySelectedFiles(ctx, request.Retries, request.Paths, func(fp string) func() bool {
			return o.updates.DataAuthorization(fp, "device-files", true, func() bool { return o.updateAuthorized(ctx, "", fp) })
		})
		return localapi.DeviceFilesResult{Code: code, Skipped: skipped, Transfers: o.updates.FileTransfersWithQueue(false)}
	case "QUEUE_MULTI":
		code := o.updates.QueueRecipients(ctx, request.Recipients, request.Paths, func(fp string) bool {
			return o.updates.DataAuthorization(fp, "device-files", true, func() bool { return o.updateAuthorized(ctx, "", fp) })()
		})
		return localapi.DeviceFilesResult{Code: code, Transfers: o.updates.FileTransfersWithQueue(false)}
	case "QUEUE_PAUSE", "QUEUE_RESUME", "QUEUE_REMOVE", "QUEUE_NEXT":
		return localapi.DeviceFilesResult{Code: o.updates.EditFileQueue(request.Action, request.ID), Transfers: o.updates.FileTransfersWithQueue(false)}
	}
	if request.Action == "STATUS" {
		result.Code = "ok"
	} else {
		authorized := func() bool { return o.updateAuthorized(ctx, "", request.Peer) }
		if request.Action != "DECLINE" && request.Action != "BATCH_DECLINE" && request.Action != "CANCEL" {
			authorized = o.updates.DataAuthorization(request.Peer, "device-files", true, authorized)
		}
		if !authorized() {
			return result
		}
		switch request.Action {
		case "LIMITS":
			if o.updates.LargeFiles(request.Peer) {
				return localapi.DeviceFilesResult{Code: "extended"}
			}
			return localapi.DeviceFilesResult{Code: "legacy"}
		case "QUEUE_RETRY":
			return localapi.DeviceFilesResult{Code: o.updates.RetryQueuedFile(ctx, request.Peer, request.ID, request.Path, authorized), Transfers: o.updates.FileTransfersWithQueue(false)}
		case "QUEUE_FOLDER":
			return localapi.DeviceFilesResult{Code: o.updates.QueueSelection(ctx, request.Peer, request.Path, request.Paths, authorized), Transfers: o.updates.FileTransfersWithQueue(false)}
		case "QUEUE_ADD":
			return localapi.DeviceFilesResult{Code: o.updates.QueueFiles(ctx, request.Peer, request.Paths, authorized), Transfers: o.updates.FileTransfersWithQueue(false)}
		case "SEND":
			result.Code = o.updates.OfferFile(ctx, request.Peer, request.Path, authorized)
		case "BATCH_ACCEPT", "BATCH_COPY", "BATCH_DECLINE":
			return localapi.DeviceFilesResult{Code: o.updates.DecideFileBatch(request.Peer, request.ID, request.Action, request.Path, authorized),
				Transfers: o.updates.FileTransfersWithBatch(false)}
		case "ACCEPT", "DECLINE", "CANCEL":
			result.Code = o.updates.DecideFile(request.Peer, request.ID, request.Action, request.Path, authorized)
		}
	}
	result.Transfers = o.updates.FileTransfers()
	return result
}
