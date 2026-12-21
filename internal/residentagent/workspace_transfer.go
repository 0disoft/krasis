package residentagent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash"
	"io"
	"time"
	"unicode/utf8"

	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/peerupdate/filetransfer"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// PairTransfer is a locally accepted object, never a peer-selected path.
// A receiver writes to private staging. Publish is called only after the
// entire staged object has been read back and verified.
type PairTransfer struct {
	current func() bool

	// Independent opts both reviewed endpoints into a dedicated data channel.
	Independent        bool
	ID, Format, SHA256 string
	Size               int64
	Source             io.ReaderAt
	Staging            interface {
		Truncate(int64) error
		Sync() error
		io.WriterAt
		io.ReaderAt
	}
	Publish func(context.Context) error
	Resume  *v1.Checkpoint
	// File opts into protected, retained storage. The receiver reports
	// progress only after both proof comparison and durable checkpoint.
	File     *peerupdate.WorkspaceFile
	Verified func(int64)
}

func (t *PairTransfer) allowed(p v1.Permissions, sending bool) bool {
	if !v1.ValidHex(t.ID, 32) || !v1.ValidHex(t.SHA256, 64) || t.Size < 0 {
		return false
	}
	if t.File != nil {
		return t.Format == "file" && p.Files && t.Size <= peerupdate.MaxDeviceFileBytes && t.Resume == nil && t.Staging == nil && t.Publish == nil && (sending && !t.File.Restore) == (t.Source != nil)
	}
	if sending && t.Source == nil || !sending && (t.Staging == nil || t.Publish == nil) {
		return false
	}
	switch t.Format {
	case "text":
		return p.Text && t.Size <= peerupdate.MaxClipboardBytes && t.Resume == nil
	case "png", "dib":
		return p.Images && t.Size > 0 && t.Size <= peerupdate.MaxClipboardImageBytes && t.Resume == nil
	case "file":
		return p.Files && t.Size <= peerupdate.MaxDeviceFileBytes
	}
	return false
}

func (l *pairLink) transfer(ctx context.Context, base string, t PairTransfer, sending bool) error {
	if t.current != nil {
		check := l.check
		l.check = func() error {
			if !t.current() {
				return v1.ErrStale
			}
			return check()
		}
		if err := l.check(); err != nil {
			return err
		}
	}
	d := l.doc
	source, target := d.Local, ""
	for id := range d.Devices {
		if id != d.Local {
			target = id
		}
	}
	if !sending {
		source, target = target, source
	}
	var offset int64
	var job *peerupdate.WorkspaceJob
	if t.File != nil {
		var err error
		job, offset, err = l.openWorkspaceFile(ctx, base, &t, sending)
		if err != nil {
			return err
		}
		defer job.Close()
	}
	if t.Resume != nil {
		cp := *t.Resume
		// Resume is expressed from the physical sender's perspective.
		d.Local = source
		if cp.Target != target || cp.Size != t.Size || !filetransfer.VerifiedOffset(cp.Offset, t.Size, filetransfer.CheckpointSize) {
			return v1.ErrDenied
		}
		if _, err := d.Resume(cp, time.Now(), t.SHA256, false); err != nil {
			return err
		}
		offset = cp.Offset
	}
	var local io.ReaderAt = t.Staging
	if sending {
		local = t.Source
	}
	buf := make([]byte, transport.MaxPayloadSize)
	h := sha256.New()
	if err := l.hashRange(local, h, offset, buf); err != nil {
		return err
	}
	// Include the prefix proof and exact accepted object in admission. Neither
	// side can substitute a different recipient, format or verified offset.
	fields := []any{t.ID, t.Format, t.SHA256, t.Size, offset, hex.EncodeToString(h.Sum(nil))}
	if job != nil {
		fields = append(fields, t.File.Name, job.Evidence())
	}
	meta, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(meta)
	m := transport.PairDecision{Version: 1, Phase: "object", Digest: hex.EncodeToString(digest[:]), Operation: l.jobOperation, Source: source, Floor: 1}
	if l.jobOperation == "" {
		state := l.journal.State()
		m.Operation, m.Floor = state.Operation, state.Floor
	}
	if job == nil {
		err = l.deadline()
	} else {
		err = l.raw.SetDeadline(fileProofDeadline(t))
	}
	if err != nil {
		return err
	}
	if _, err = l.ExchangePair(m, sending); err != nil {
		return err
	}
	for pos := offset; pos < t.Size; {
		if err = l.check(); err != nil {
			return err
		}
		if err = l.deadline(); err != nil {
			return err
		}
		block := buf[:min(int64(len(buf)), t.Size-pos)]
		if sending {
			if _, err = io.ReadFull(io.NewSectionReader(local, pos, int64(len(block))), block); err != nil {
				return err
			}
			if err = l.Writer.WriteFrame(transport.Frame{Kind: transport.MessageControl, Payload: block}); err != nil {
				return err
			}
		} else {
			f, e := l.Reader.ReadFrameInto(buf)
			if e != nil {
				return e
			}
			if f.Kind != transport.MessageControl || len(f.Payload) != len(block) {
				return v1.ErrInvalid
			}
			n, e := t.Staging.WriteAt(f.Payload, pos)
			if e != nil {
				return e
			}
			if n != len(block) {
				return io.ErrShortWrite
			}
		}
		if job != nil && sending {
			h.Write(block)
		}
		pos += int64(len(block))
		if job != nil && filetransfer.VerifiedOffset(pos, t.Size, filetransfer.CheckpointSize) {
			if !sending {
				if err = t.Staging.Sync(); err != nil {
					return err
				}
				if err = l.hashRange(io.NewSectionReader(local, offset, pos-offset), h, pos-offset, buf); err != nil {
					return err
				}
			}
			proof := m
			proof.Phase = "file-progress"
			proof.Digest = hex.EncodeToString(h.Sum(nil))
			if err = l.deadline(); err != nil {
				return err
			}
			if _, err = l.ExchangePair(proof, sending); err != nil {
				return err
			}
			if !sending {
				if err = job.Advance(pos); err != nil {
					return err
				}
				if t.Verified != nil {
					t.Verified(pos)
				}
			}
			offset = pos
		}
	}
	authorize := func() error {
		if err := l.check(); err != nil {
			return err
		}
		if l.beforePublish != nil {
			// The receiver requests release only after verifying the full
			// object. A cancelled sender cannot authorize that request.
			release := m
			release.Phase = "data-verified-v1"
			deadline := time.Now().Add(30 * time.Second)
			if job != nil {
				deadline = fileProofDeadline(t)
			}
			if err := l.raw.SetDeadline(deadline); err != nil {
				return err
			}
			if _, err := l.ExchangePair(release, !sending); err != nil {
				return err
			}
			if err := l.beforePublish(); err != nil {
				return err
			}
			release.Phase = "data-release-v1"
			if _, err := l.ExchangePair(release, sending); err != nil {
				return err
			}
			if err := l.check(); err != nil {
				return err
			}
			return l.validateJob()
		}
		return ctx.Err()
	}
	if sending && l.beforePublish != nil {
		if err = authorize(); err != nil {
			return err
		}
	} else if job != nil && !sending {
		if err = l.check(); err != nil {
			return err
		}
		if err = job.Publish(ctx, authorize); err != nil {
			return err
		}
		if l.desktop != nil {
			if err = l.desktop.RecordWorkspaceReceipt(job); err != nil {
				return err
			}
		}
	} else if !sending {
		if err = t.Staging.Truncate(t.Size); err != nil {
			return err
		}
		if err = t.Staging.Sync(); err != nil {
			return err
		}
		h.Reset()
		if err = l.hashRange(local, h, t.Size, buf); err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != t.SHA256 {
			return v1.ErrDenied
		}
		if t.Format != "file" {
			data := make([]byte, t.Size)
			if _, err = io.ReadFull(io.NewSectionReader(local, 0, t.Size), data); err != nil {
				return err
			}
			if t.Format == "text" {
				if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
					return v1.ErrDenied
				}
			} else if !peerupdate.ValidClipboardImage(t.Format, data) {
				return v1.ErrDenied
			}
		}
		if err = authorize(); err != nil {
			return err
		}
		if err = t.Publish(ctx); err != nil {
			return err
		}
	}
	m.Phase = "stored"
	deadline := time.Now().Add(30 * time.Second)
	if job != nil {
		deadline = fileProofDeadline(t)
	}
	if err = l.raw.SetDeadline(deadline); err != nil {
		return err
	}
	_, err = l.ExchangePair(m, !sending)
	if err == nil && job != nil && sending {
		return job.Sent()
	}
	return err
}

func fileProofDeadline(t PairTransfer) time.Time {
	deadline := time.Now().Add(30*time.Second + time.Duration(t.Size/(4<<20))*time.Second)
	if t.File.Until.Before(deadline) {
		return t.File.Until
	}
	return deadline
}

func (l *pairLink) hashRange(r io.ReaderAt, h hash.Hash, size int64, buf []byte) error {
	for off := int64(0); off < size; {
		if err := l.check(); err != nil {
			return err
		}
		n := min(int64(1<<20), size-off)
		copied, err := io.CopyBuffer(h, io.NewSectionReader(r, off, n), buf)
		if copied != n {
			if err != nil {
				return err
			}
			return io.EOF
		}
		off += n
	}
	return nil
}

func (l *pairLink) openWorkspaceFile(ctx context.Context, base string, t *PairTransfer, sending bool) (_ *peerupdate.WorkspaceJob, _ int64, result error) {
	d := l.doc
	offer := peerupdate.FileOffer{ID: t.ID, Name: t.File.Name, Bytes: t.Size, SHA256: t.SHA256}
	job, err := peerupdate.OpenWorkspaceFile(ctx, base, d, offer, *t.File, sending, t.Source)
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		if result != nil {
			job.Close()
		}
	}()
	var offset int64
	original := l.check
	l.check = func() error {
		if !time.Now().Before(t.File.Until) {
			return v1.ErrDenied
		}
		return original()
	}
	if err = l.check(); err != nil {
		return nil, 0, err
	}
	if err = l.raw.SetDeadline(fileProofDeadline(*t)); err != nil {
		return nil, 0, err
	}
	if sending {
		t.Source = job.File()
		f, e := l.Reader.ReadFrame()
		if e != nil {
			return nil, 0, e
		}
		if f.Kind != transport.MessageControl || len(f.Payload) != 8 {
			return nil, 0, v1.ErrDenied
		}
		offset = int64(binary.BigEndian.Uint64(f.Payload))
		if !filetransfer.VerifiedOffset(offset, t.Size, filetransfer.CheckpointSize) || !t.File.Restore && offset != 0 {
			return nil, 0, v1.ErrDenied
		}
	} else {
		t.Staging = job.File()
		offset = job.Offset()
		if err = l.Writer.WriteFrame(transport.Frame{Kind: transport.MessageControl, Payload: binary.BigEndian.AppendUint64(nil, uint64(offset))}); err != nil {
			return nil, 0, err
		}
	}

	return job, offset, nil
}
