package peerupdate

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
)

const (
	fileBatchSendName    = "device-file-send-batch.json"
	fileBatchReceiveName = "device-file-receive-batch.json"
	fileBatchStateLimit  = 256 << 10
)

var errBatchState = errors.New("file batch state unavailable")

func readBatchState(dir *securefs.Directory, name string, target any) error {
	file, err := dir.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := peercredentials.ValidateSecurityFileHandle(file); err != nil {
		return err
	}
	body := &io.LimitedReader{R: file, N: fileBatchStateLimit + 1}
	d := json.NewDecoder(body)
	d.DisallowUnknownFields()
	if d.Decode(target) != nil || d.Decode(new(any)) != io.EOF || body.N == 0 {
		return errBatchState
	}
	return nil
}

func (f *deviceFiles) saveSendBatch(b sendFileBatch) bool {
	if f.history.directory == nil || f.batchSendBlocked || !b.Manifest.valid() {
		return false
	}
	data, err := json.Marshal(b)
	if err != nil || len(data) > fileBatchStateLimit {
		return false
	}
	if replaceFileState(f.history.directory, fileBatchSendName, data) != nil {
		// Keep the reviewed identities private until the manifest is durable.
		f.queue.pendingBatch = &b
		return false
	}
	f.queue.pendingBatch = nil
	f.batchOut = b
	return true
}

func (f *deviceFiles) saveReceiveBatch(b receiveFileBatch) bool {
	if f.history.directory == nil || f.batchReceiveBlocked || !b.valid() {
		return false
	}
	data, err := json.Marshal(b)
	if err != nil || len(data) > fileBatchStateLimit || replaceFileState(f.history.directory, fileBatchReceiveName, data) != nil {
		return false
	}
	f.batchIn = b
	f.pendingBatchCompletion = false
	return true
}

func (f *deviceFiles) restoreFileBatches() {
	dir := f.history.directory
	if dir == nil {
		return
	}
	var out sendFileBatch
	err := readBatchState(dir, fileBatchSendName, &out)
	if err == nil && validID(out.Peer, 64) && out.Manifest.valid() {
		if out.Peer == f.queue.Peer && out.Manifest.ID == f.queue.ID {
			f.batchOut = out
		}
	} else {
		f.batchSendBlocked = !errors.Is(err, os.ErrNotExist)
	}
	var in receiveFileBatch
	err = readBatchState(dir, fileBatchReceiveName, &in)
	if err == nil && in.valid() {
		f.batchIn = in
		// The regular checkpoint is restored first. If shutdown occurred
		// before recording this position, commit it before exposing a receipt.
		if j := f.in[in.Peer]; j != nil && j.acceptedReceive() && j.Directory == in.destination(j.offer) {
			if index := slices.Index(in.Manifest.Files, j.offer); index >= in.Started {
				in.Started = index + 1
				if !f.saveReceiveBatch(in) {
					f.finishIncoming(j, fileFailed)
				}
			}
		}
	} else {
		f.batchReceiveBlocked = !errors.Is(err, os.ErrNotExist)
	}
}
