package peerupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/peerupdate/filetransfer"
	"github.com/0disoft/krasis/internal/securefs"
)

const (
	FileResumeGeneration  = 602
	fileResumeLifetime    = 15 * time.Minute
	fileChunkSize         = filetransfer.CheckpointSize
	fileBytesPerSecond    = 4 << 20
	sendCheckpointName    = "device-send.json"
	receiveCheckpointName = "device-receive.json"
)

type fileCheckpoint struct {
	Peer      string    `json:"peer"`
	Offer     FileOffer `json:"offer"`
	Directory string    `json:"directory,omitempty"`
	Offset    int64     `json:"offset"`
	Until     time.Time `json:"until"`
}

func (c fileCheckpoint) valid(incoming bool, now time.Time) bool {
	if !validID(c.Peer, 64) || !c.Offer.valid() || !filetransfer.VerifiedOffset(c.Offset, c.Offer.Bytes, fileChunkSize) ||
		c.Until.IsZero() || c.Until.After(now.Add(c.Offer.lifetime())) {
		return false
	}
	if incoming {
		return validReceivedPath(c.Directory, c.Offer.Folder)
	}
	return c.Directory == "" && c.Offset == 0
}

func (f *deviceFiles) loadCheckpoint(name string) (fileCheckpoint, error) {
	var c fileCheckpoint
	if err := readCheckpointRecord(f.history.directory, name, &c); err != nil {
		return fileCheckpoint{}, err
	}
	if !c.valid(name == receiveCheckpointName, time.Now()) {
		return fileCheckpoint{}, ErrDenied
	}
	return c, nil
}

func readCheckpointRecord(dir *securefs.Directory, name string, dst any) error {
	file, err := dir.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := peercredentials.ValidateSecurityFileHandle(file); err != nil {
		return err
	}
	if !filetransfer.DecodeRecord(file, 64<<10, dst) {
		return ErrDenied
	}
	return nil
}

func (f *deviceFiles) saveCheckpoint(name string, job *fileJob, offset int64) error {
	c := fileCheckpoint{Peer: job.Peer, Offer: job.offer, Directory: job.Directory, Offset: offset, Until: job.deadline}
	return writeCheckpointRecord(f.history.directory, name, c, name == receiveCheckpointName, c)
}

func writeCheckpointRecord(dir *securefs.Directory, name string, c fileCheckpoint, incoming bool, record any) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if !c.valid(incoming, time.Now()) {
		return ErrDenied
	}
	return replaceFileState(dir, name, data)
}

func sendSpoolName(id string) string   { return ".device-send-" + id }
func receivePartName(id string) string { return ".krasis-part-" + id }

func openPrivateReceived(path string) (*securefs.Directory, error) {
	dir, err := securefs.OpenDirectory(path)
	if err == nil {
		err = peercredentials.ValidateSecurityDirectoryHandle(dir.Handle())
	}
	if err != nil {
		if dir != nil {
			_ = dir.Close()
		}
		return nil, err
	}
	return dir, nil
}

func createPrivateFile(dir *securefs.Directory, name string) (*os.File, error) {
	file, err := dir.CreateExclusive(name, 0600)
	if err == nil {
		err = peercredentials.ProtectSecurityFileHandle(file)
		if err != nil {
			_ = file.Close()
			_ = dir.Remove(name)
		}
	}
	return file, err
}

func checkFileHash(ctx context.Context, f *os.File, offer FileOffer) error {
	st, err := f.Stat()
	if err != nil || st.Size() != offer.Bytes {
		return ErrDenied
	}
	hash := sha256.New()
	n, err := io.Copy(hash, &fileContextReader{Context: ctx, Reader: io.NewSectionReader(f, 0, offer.Bytes)})
	if err != nil || n != offer.Bytes || hex.EncodeToString(hash.Sum(nil)) != offer.SHA256 {
		return ErrDenied
	}
	return nil
}

func (f *deviceFiles) restoreResumable() {
	dir := f.history.directory
	if dir == nil {
		return
	}
	f.resumeReady = true
	for _, name := range []string{sendCheckpointName, receiveCheckpointName} {
		checkpoint, err := f.loadCheckpoint(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			// Preserve unfamiliar or damaged local state for recovery.
			f.resumeReady = false
			continue
		}
		if name == sendCheckpointName {
			f.restoreSender(checkpoint)
		} else {
			f.restoreReceiver(checkpoint)
		}
	}
	if !f.resumeReady {
		return
	}
	// An interrupted offer can leave an unreferenced staging file.
	names, err := dir.ReadNames()
	if err != nil {
		return
	}
	for _, name := range names {
		id, staged := strings.CutPrefix(name, ".device-send-")
		if staged && validID(id, 32) && (f.out == nil || f.out.ID != id) {
			_ = dir.Remove(name)
		}
	}
}

func (f *deviceFiles) restoreSender(c fileCheckpoint) {
	dir := f.history.directory
	file, err := openVerifiedSpool(context.Background(), dir, sendSpoolName(c.Offer.ID), c.Offer)
	if err == nil && time.Now().Before(c.Until) {
		f.out = f.newJob(c.Peer, fileWaiting, c.Offer, false, true, c.Until)
		f.out.file = file
		return
	}
	if file != nil {
		_ = file.Close()
	}
	_ = dir.Remove(sendCheckpointName)
}

func openVerifiedSpool(ctx context.Context, dir *securefs.Directory, name string, offer FileOffer) (*os.File, error) {
	file, err := dir.Open(name)
	if err == nil {
		err = peercredentials.ValidateSecurityFileHandle(file)
		if err == nil {
			err = checkFileHash(ctx, file, offer)
		}
	}
	if err != nil && file != nil {
		file.Close()
		file = nil
	}
	return file, err
}

func (f *deviceFiles) restoreReceiver(c fileCheckpoint) {
	dir, err := openPrivateReceived(c.Directory)
	j := &fileJob{FileTransferJob: FileTransferJob{ID: c.Offer.ID, Peer: c.Peer, Name: c.Offer.Name, Bytes: c.Offer.Bytes, Directory: c.Directory},
		offer: c.Offer, resumable: true, checkpoint: true, deadline: c.Until, offset: c.Offset, dir: dir}
	// A terminal receipt can reach disk before finishIncoming removes the
	// checkpoint. Do not revive that receive or rewrite its original result.
	if receipt := f.historyReceipt(c.Peer, c.Offer.ID); receipt != nil && receipt.State != fileDone {
		f.discardReceiveCheckpoint(j)
		j.release()
		return
	}
	if err == nil {
		err = f.inspectPart(j)
	}
	switch {
	case err == nil && j.State == fileDone:
		// The atomic promotion survived but its receipt may not have been sent.
		f.finishIncoming(j, fileDone)
	case err != nil || !time.Now().Before(c.Until):
		state := fileFailed
		if err == nil {
			state = fileExpired
		}
		f.finishIncoming(j, state)
	default:
		task := f.newJob(c.Peer, fileAccepted, c.Offer, true, true, c.Until)
		task.dir, task.Directory, task.offset, task.checkpoint = dir, c.Directory, c.Offset, true
		f.in = map[string]*fileJob{c.Peer: task}
	}
}

func (f *deviceFiles) inspectPart(job *fileJob) error {
	part, err := job.dir.OpenReadWrite(receivePartName(job.ID))
	if errors.Is(err, os.ErrNotExist) && job.offset == job.Bytes {
		saved, err := job.dir.Open(job.Name)
		if err != nil {
			return err
		}
		defer saved.Close()
		if err := checkFileHash(context.Background(), saved, job.offer); err != nil {
			return err
		}
		job.State = fileDone
		return nil
	}
	if err != nil {
		return err
	}
	defer part.Close()
	return verifyPartial(part, job.offset, job.Bytes)
}

func verifyPartial(part *os.File, offset, size int64) error {
	if err := peercredentials.ValidateSecurityFileHandle(part); err != nil {
		return err
	}
	st, err := part.Stat()
	if err != nil || st.Size() < offset || st.Size() > size {
		return ErrDenied
	}
	// Discard a chunk written just before the process stopped, before its
	// checkpoint could be committed. The sender will supply it again.
	return part.Truncate(offset)
}
