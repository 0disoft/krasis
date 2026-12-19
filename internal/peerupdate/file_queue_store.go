package peerupdate

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/peerupdate/filetransfer"
	"github.com/0disoft/krasis/internal/securefs"
)

const (
	FileQueueGeneration = 605
	LegacyQueuedFiles   = 12
	MaxQueuedFiles      = 50
	fileQueueName       = "device-send-queue.json"
	fileQueueBytes      = 512 << 10
	fileQueued          = "QUEUED"
	fileQueueActive     = "ACTIVE"
)

type QueuedFile struct {
	Folder string `json:"folder,omitempty"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Bytes  int64  `json:"bytes"`
	State  string `json:"state"`
	Code   string `json:"code,omitempty"`
}

type FileQueueView struct {
	MaxRecipients int               `json:"maxRecipients,omitempty"`
	Others        []FileDestination `json:"others,omitempty"`
	ID            string            `json:"id,omitempty"`
	Peer          string            `json:"peer,omitempty"`
	Paused        bool              `json:"paused,omitempty"`
	Unavailable   bool              `json:"unavailable,omitempty"`
	Items         []QueuedFile      `json:"items,omitempty"`
}

type queuedFile struct {
	QueuedFile
	Source *queuedFileSource `json:"source,omitempty"`
}

type fileQueue struct {
	Others  []queuedDestination `json:"others,omitempty"`
	ID      string              `json:"id"`
	Peer    string              `json:"peer"`
	Paused  bool                `json:"paused,omitempty"`
	Items   []queuedFile        `json:"items"`
	blocked bool

	pendingWrite bool // In-memory worker state, never set on a failed load.
	pendingBatch *sendFileBatch
}

func readFileQueue(dir *securefs.Directory) (fileQueue, error) {
	file, err := dir.Open(fileQueueName)
	if err != nil {
		return fileQueue{}, err
	}
	defer file.Close()
	if err := peercredentials.ValidateSecurityFileHandle(file); err != nil {
		return fileQueue{}, err
	}
	var queue fileQueue
	if !filetransfer.DecodeRecord(file, fileQueueBytes*MaxFileRecipients, &queue) || !queue.valid() {
		return fileQueue{}, ErrDenied
	}
	info, err := file.Stat()
	if err != nil || info.Size() > int64(fileQueueBytes*(1+len(queue.Others))) {
		return fileQueue{}, ErrDenied
	}
	return queue, nil
}

func (q fileQueue) validCurrent() bool {
	if !validID(q.ID, 32) || !validID(q.Peer, 64) || len(q.Items) == 0 || len(q.Items) > MaxQueuedFiles {
		return false
	}
	seen := make(map[string]bool, len(q.Items))
	activeOrPending := false
	for _, item := range q.Items {
		if !validFolderName(item.Folder, item.Name) || !validID(item.ID, 32) || seen[item.ID] || !validDeviceFileName(item.Name) || item.Bytes < 0 || item.Bytes > MaxDeviceFileBytes {
			return false
		}
		seen[item.ID] = true
		if item.State != fileQueued && item.Source != nil {
			return false
		}
		if item.State != fileFailed && item.Code != "" {
			return false
		}
		switch item.State {
		case fileQueued:
			if item.Source == nil || !ValidQueuedFilePath(item.Source.Path) || filepath.Base(item.Source.Path) != item.Name || item.Source.Index == 0 || item.Source.Modified.IsZero() {
				return false
			}
			activeOrPending = true
		case fileQueueActive:
			if activeOrPending {
				return false
			}
			activeOrPending = true
		case fileFailed:
			switch item.Code {
			case "disk_space", "invalid_file", "file_too_large", "source_changed", "resume_unavailable", "unavailable", "interrupted", "":
			default:
				return false
			}
		default:
			if !terminalFileState(item.State) {
				return false
			}
		}
	}
	return validTree(q.tree())
}

func (f *deviceFiles) saveFileQueue(q fileQueue) bool {
	return !f.queue.blocked && f.writeFileQueue(q)
}

func (f *deviceFiles) writeFileQueue(q fileQueue) bool {
	if f.history.directory == nil || !q.valid() {
		return false
	}
	data, err := json.Marshal(q)
	if err != nil || len(data) > fileQueueBytes*(1+len(q.Others)) || replaceFileState(f.history.directory, fileQueueName, data) != nil {
		return false
	}
	f.queue = q
	if !q.Paused && (q.next() >= 0 || q.nextPeer() >= 0) {
		f.wakeQueue()
	}
	return true
}

func (f *deviceFiles) restoreFileQueue() {
	if f.history.directory == nil {
		f.queue.blocked = true
		return
	}
	queue, err := readFileQueue(f.history.directory)
	if err != nil {
		f.queue.blocked = !errors.Is(err, os.ErrNotExist)
		return
	}
	f.queue = queue
	if f.out != nil && f.out.Peer == queue.Peer {
		for _, item := range queue.Items {
			if item.ID == f.out.ID && item.State != fileQueueActive && item.State != fileQueued {
				// A terminal queue record can survive a crash before the old
				// checkpoint is deleted. It must never publish another offer.
				f.finishOutgoing(f.out, item.State)
				break
			}
		}
	}
	index := slices.IndexFunc(queue.Items, func(item queuedFile) bool { return item.State == fileQueueActive })
	if index >= 0 && (f.out == nil || f.out.ID != queue.Items[index].ID || f.out.Peer != queue.Peer) {
		// The offer may already have been published before the process stopped.
		// Only an existing resumable checkpoint can restore that offer safely.
		f.finishQueueFile(queue.Items[index].ID, fileFailed, "interrupted")
	}
}
