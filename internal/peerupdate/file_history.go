package peerupdate

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/securefs"
)

const (
	receivedHistoryName  = "received-files.json"
	receivedHistoryLimit = 100
	ReceivedHistoryBytes = 1 << 20
)

type ReceivedFile struct {
	FileTransferJob
	FinishedMillis int64 `json:"finishedMillis"`
}

type receivedHistory struct {
	directory    *securefs.Directory
	items        []ReceivedFile
	blocked      bool // A failed load must never overwrite the stored history.
	unsaved      bool
	pendingWrite bool // Only a failed disk write can be retried from items.
}

func (h *receivedHistory) open(path string) {
	// History modifies files relative to this handle. It never renames or
	// deletes the updates directory itself, which the launcher must pin.
	dir, err := securefs.OpenReadDirectory(path)
	if err != nil {
		h.blocked = true
		return
	}
	h.directory = dir
	items, err := readReceivedHistory(dir)
	if !errors.Is(err, os.ErrNotExist) {
		h.blocked = err != nil
		h.items = items
	}
}

func readReceivedHistory(dir *securefs.Directory) ([]ReceivedFile, error) {
	f, err := dir.Open(receivedHistoryName)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := peercredentials.ValidateSecurityFileHandle(f); err != nil {
		return nil, err
	}
	limited := &io.LimitedReader{R: f, N: ReceivedHistoryBytes + 1}
	d := json.NewDecoder(limited)
	d.DisallowUnknownFields()
	items := []ReceivedFile{}
	if d.Decode(&items) != nil || d.Decode(new(any)) != io.EOF || limited.N == 0 || items == nil || len(items) > receivedHistoryLimit {
		return nil, ErrDenied
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		key := item.Peer + item.ID
		if !item.valid() || seen[key] {
			return nil, ErrDenied
		}
		seen[key] = true
	}
	return items, nil
}

func (r ReceivedFile) valid() bool {
	if !validID(r.Peer, 64) || !validID(r.ID, 32) || !validDeviceFileName(r.Name) ||
		r.Bytes < 0 || r.Bytes > MaxDeviceFileBytes || r.FinishedMillis <= 0 || r.FinishedMillis > 8_640_000_000_000_000 {
		return false
	}
	if r.State == fileDone {
		return len(r.Directory) <= 8192 && filepath.IsAbs(r.Directory)
	}
	return terminalFileState(r.State) && r.Directory == ""
}

func (h *receivedHistory) record(job FileTransferJob) {
	if h.directory == nil && !h.blocked {
		return // Older generations keep their original in-memory job view.
	}
	if job.State != fileDone {
		job.Directory = ""
	}
	item := ReceivedFile{FileTransferJob: job, FinishedMillis: time.Now().UnixMilli()}
	if !item.valid() {
		h.unsaved = true
		return
	}
	for index, previous := range h.items {
		if previous.Peer != item.Peer || previous.ID != item.ID {
			continue
		}
		// Keep a verified save if the same offer reappears after a restart.
		if previous.State == fileDone {
			if h.unsaved && !h.blocked {
				h.unsaved = h.save() != nil
			}
			return
		}
		h.items = append(h.items[:index], h.items[index+1:]...)
		break
	}
	h.items = append([]ReceivedFile{item}, h.items[:min(len(h.items), receivedHistoryLimit-1)]...)
	if !h.blocked {
		h.unsaved = h.save() != nil
	}
}

// Retry the same snapshot under the file lock, never the transfer or its timestamp.
func (h *receivedHistory) retryWrite() error {
	if !h.pendingWrite || h.blocked {
		return nil
	}
	err := h.save()
	h.unsaved = err != nil
	return err
}

func (h *receivedHistory) save() error {
	h.pendingWrite = false
	data, err := json.Marshal(h.items)
	if err != nil {
		return err
	}
	if len(data) > ReceivedHistoryBytes {
		return ErrDenied
	}
	err = replaceFileState(h.directory, receivedHistoryName, data)
	h.pendingWrite = err != nil
	return err
}

func replaceFileState(dir *securefs.Directory, destination string, data []byte) error {
	f, name, err := dir.CreateTemporary(".file-state-", 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(name)
	if err = peercredentials.ProtectSecurityFileHandle(f); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return dir.Replace(name, destination)
}
