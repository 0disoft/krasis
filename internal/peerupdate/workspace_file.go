package peerupdate

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/peerupdate/filetransfer"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// WorkspaceFile is a local decision. No wire field supplies a path or
// authorizes a replacement. Both endpoints retain the original evidence.
type WorkspaceFile struct {
	Name, Downloads string
	Until           time.Time
	Restore         bool
	Approval        FileReplacement
}

type FileReplacement struct {
	OfferID, Previous, Current string
	Grant                      uint64
}

type workspaceCheckpoint struct {
	File      fileCheckpoint
	Origin    v1.Checkpoint
	Published bool
}

// WorkspaceJob is owned by one locked pair runner. Its record namespace
// is separate from the legacy automatic resume queue.
type WorkspaceJob struct {
	root, dir  *securefs.Directory
	file       *os.File
	record     workspaceCheckpoint
	name, part string
	incoming   bool
}

func (j *WorkspaceJob) Close() {
	if j.file != nil {
		j.file.Close()
	}
	if j.dir != nil {
		j.dir.Close()
	}
	if j.root != nil {
		j.root.Close()
	}
}
func (j *WorkspaceJob) File() *os.File          { return j.file }
func (j *WorkspaceJob) Offset() int64           { return j.record.File.Offset }
func (j *WorkspaceJob) Evidence() v1.Checkpoint { return j.record.Origin }

func (j *WorkspaceJob) save() error {
	return writeCheckpointRecord(j.root, j.name, j.record.File, j.incoming, j.record)
}

func workspaceFileRecord(id string, sending bool) string {
	if sending {
		return "workspace-v1-send-" + id + ".json"
	}
	return "workspace-v1-receive-" + id + ".json"
}

func (r workspaceCheckpoint) valid(sending bool, now time.Time) bool {
	f, cp := r.File, r.Origin
	peer := cp.SourceKey
	if sending {
		peer = cp.Key
	}
	return f.valid(!sending, now) && f.Offer.Folder == "" && now.Before(f.Until) && f.Until.Equal(cp.Until) &&
		f.Peer == peer && cp.ContentHash == f.Offer.SHA256 && cp.Size == f.Offer.Bytes && cp.Offset == 0 &&
		cp.Grant != 0 && cp.Generation != 0 && v1.ValidHex(cp.SourceKey, 64) && v1.ValidHex(cp.Key, 64) &&
		v1.ValidHex(cp.Workspace, 32) && v1.ValidHex(cp.Source, 32) && v1.ValidHex(cp.Target, 32) && cp.Source != cp.Target &&
		(!r.Published || !sending && f.Offset == f.Offer.Bytes)
}

// ReviewWorkspaceFile reads the original local offer for review after
// restart. Only OpenWorkspaceFile can authorize a matching staged file.
func ReviewWorkspaceFile(base, id string, sending bool) (FileOffer, v1.Checkpoint, error) {
	if !v1.ValidHex(id, 32) {
		return FileOffer{}, v1.Checkpoint{}, ErrDenied
	}
	dir, err := productidentity.PrepareLaunch(base)
	if err != nil {
		return FileOffer{}, v1.Checkpoint{}, err
	}
	defer dir.Close()
	var rec workspaceCheckpoint
	if err = readCheckpointRecord(dir, workspaceFileRecord(id, sending), &rec); err != nil {
		return FileOffer{}, v1.Checkpoint{}, err
	}
	if !rec.valid(sending, time.Now()) || rec.File.Offer.ID != id {
		return FileOffer{}, v1.Checkpoint{}, ErrDenied
	}
	cp := rec.Origin
	cp.Offset = rec.File.Offset
	return rec.File.Offer, cp, nil
}

func OpenWorkspaceFile(ctx context.Context, base string, d v1.Document, offer FileOffer, request WorkspaceFile, sending bool, source io.ReaderAt) (*WorkspaceJob, error) {
	now := time.Now()
	if _, err := d.PairDigest(); err != nil || !offer.valid() || offer.Folder != "" || offer.Name != request.Name || strings.HasPrefix(strings.ToLower(offer.Name), ".krasis-") || !now.Before(request.Until) || request.Until.After(now.Add(offer.lifetime())) {
		return nil, ErrDenied
	}
	src, dst := d.Local, d.Other()
	if !sending {
		src, dst = dst, src
	}
	d.Local = src
	var grant uint64
	for _, g := range d.Spaces[d.Active].Grants {
		if g.Source == src && g.Target == dst && g.Files {
			grant = g.Revision
		}
	}
	if grant == 0 {
		return nil, ErrDenied
	}
	dev := d.Devices[dst]
	cp := v1.Checkpoint{Workspace: d.Active, Source: src, Target: dst, SourceKey: d.Devices[src].Key, Key: dev.Key, Grant: grant, Generation: dev.Generation, Size: offer.Bytes, ContentHash: offer.SHA256, Until: request.Until.UTC()}
	j := &WorkspaceJob{incoming: !sending, name: workspaceFileRecord(offer.ID, sending), part: ".workspace-v1-spool-" + offer.ID}
	peer := cp.Key
	if !sending {

		j.part = ".krasis-v1-part-" + offer.ID
		peer = cp.SourceKey
	}
	root, err := productidentity.PrepareLaunch(base)
	if err != nil {
		return nil, err
	}
	j.root = root
	ok := false
	defer func() {
		if !ok {
			j.Close()
		}
	}()
	err = readCheckpointRecord(root, j.name, &j.record)
	if request.Restore {
		if err != nil {
			return nil, err
		}
		f, old := j.record.File, j.record.Origin
		if !j.record.valid(sending, now) || f.Offer != offer {
			return nil, ErrDenied
		}
		old.Offset = f.Offset
		cp.Offset = f.Offset
		approved := old.Key != dev.Key && request.Approval == (FileReplacement{OfferID: offer.ID, Previous: old.Key, Current: dev.Key, Grant: grant})
		if !approved && request.Approval != (FileReplacement{}) {
			return nil, ErrDenied
		}
		next, e := d.Resume(old, now, offer.SHA256, approved)
		if e != nil || next != cp {
			return nil, ErrDenied
		}
	} else {
		if !errors.Is(err, os.ErrNotExist) || request.Approval != (FileReplacement{}) {
			return nil, ErrDenied
		}
		j.record = workspaceCheckpoint{Origin: cp, File: fileCheckpoint{Offer: offer, Until: cp.Until, Peer: peer}}
	}
	if sending {
		err = j.openSource(ctx, request, source)
	} else {
		err = j.openDestination(ctx, request)
	}
	if err != nil {
		return nil, err
	}
	if !request.Restore {
		if err = j.save(); err != nil {
			j.file.Close()
			if sending {
				root.Remove(j.part)
			} else {
				j.dir.Remove(j.part)
			}
			return nil, err
		}
	}
	ok = true
	return j, nil
}

func (j *WorkspaceJob) openSource(ctx context.Context, r WorkspaceFile, source io.ReaderAt) error {
	offer := j.record.File.Offer
	if r.Restore {
		var err error
		j.file, err = openVerifiedSpool(ctx, j.root, j.part, offer)
		return err
	}
	if source == nil {
		return ErrDenied
	}
	f, err := createPrivateFile(j.root, j.part)
	if err != nil {
		return err
	}
	j.file = f
	if _, err = io.CopyN(f, &fileContextReader{Context: ctx, Reader: io.NewSectionReader(source, 0, offer.Bytes)}, offer.Bytes); err == nil {
		err = f.Sync()
	}
	if err == nil {
		err = checkFileHash(ctx, f, offer)
	}
	if err != nil {
		f.Close()
		j.root.Remove(j.part)
	}
	return err
}

func (j *WorkspaceJob) openDestination(ctx context.Context, r WorkspaceFile) error {
	var err error
	f := &j.record.File
	if !r.Restore {
		j.dir, f.Directory, err = openReceivedDirectory(r.Downloads)
		if err != nil {
			return err
		}
		j.file, err = createPrivateFile(j.dir, j.part)
		return err
	}
	if filepath.Join(r.Downloads, receivedDirectory) != f.Directory {
		return ErrDenied
	}
	j.dir, err = openPrivateReceived(f.Directory)
	if err != nil {
		return err
	}
	if !j.record.Published {
		j.file, err = j.dir.OpenReadWrite(j.part)
		if err == nil {
			return verifyPartial(j.file, f.Offset, f.Offer.Bytes)
		}
		if !errors.Is(err, os.ErrNotExist) || f.Offset != f.Offer.Bytes {
			return err
		}
	}
	// Promotion can survive a crash before the receipt is recorded.
	j.file, err = j.dir.Open(f.Offer.Name)
	if err != nil {
		return err
	}
	if err = peercredentials.ValidateSecurityFileHandle(j.file); err != nil {
		return err
	}
	if err = checkFileHash(ctx, j.file, f.Offer); err != nil {
		return err
	}
	j.record.Published = true
	return j.save()
}

func (j *WorkspaceJob) Advance(offset int64) error {
	f := &j.record.File
	if !j.incoming || j.record.Published || !time.Now().Before(f.Until) || offset <= f.Offset || offset-f.Offset > fileChunkSize || !filetransfer.VerifiedOffset(offset, f.Offer.Bytes, fileChunkSize) {
		return ErrDenied
	}
	f.Offset = offset
	return j.save()
}

func (j *WorkspaceJob) Publish(ctx context.Context, check func() error) error {
	f := j.record.File
	if !j.incoming || f.Offset != f.Offer.Bytes || ctx.Err() != nil || !time.Now().Before(f.Until) {
		return ErrDenied
	}
	if !j.record.Published {
		if err := checkFileHash(ctx, j.file, f.Offer); err != nil {
			return err
		}
	}
	if err := check(); err != nil {
		return err
	}
	if !time.Now().Before(f.Until) {
		return ErrDenied
	}
	if j.record.Published {
		return nil
	}
	if err := j.file.Close(); err != nil {
		return err
	}
	j.file = nil
	if ctx.Err() != nil || !time.Now().Before(f.Until) {
		return ErrDenied
	}
	if err := j.dir.PromoteNoReplace(j.part, f.Offer.Name); err != nil {
		return err
	}
	j.record.Published = true
	return j.save()
}

func (j *WorkspaceJob) Sent() error {
	if j.incoming {
		return ErrDenied
	}
	if err := j.file.Close(); err != nil {
		return err
	}
	j.file = nil
	if err := j.root.Remove(j.part); err != nil {
		return err
	}
	return j.root.Remove(j.name)
}
