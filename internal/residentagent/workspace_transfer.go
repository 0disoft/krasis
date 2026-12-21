package residentagent

import (
	"bytes"
	"context"
	"crypto/sha256"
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
}

func (t *PairTransfer) allowed(p v1.Permissions, sending bool) bool {
	if !v1.ValidHex(t.ID, 32) || !v1.ValidHex(t.SHA256, 64) || t.Size < 0 ||
		sending && t.Source == nil || !sending && (t.Staging == nil || t.Publish == nil) {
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

func (l *pairLink) transfer(ctx context.Context, t PairTransfer, sending bool) error {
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
	if t.Resume != nil {
		cp := *t.Resume
		// Resume is expressed from the physical sender's perspective.
		d.Local = source
		if cp.Target != target || cp.Size != t.Size || !filetransfer.VerifiedOffset(cp.Offset, t.Size, 1<<20) {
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
	h := sha256.New()
	if err := l.hashRange(local, h, offset); err != nil {
		return err
	}
	// Include the prefix proof and exact accepted object in admission. Neither
	// side can substitute a different recipient, format or verified offset.
	meta, err := json.Marshal([]any{t.ID, t.Format, t.SHA256, t.Size, offset, hex.EncodeToString(h.Sum(nil))})
	if err != nil {
		return err
	}
	digest := sha256.Sum256(meta)
	state := l.journal.State()
	m := transport.PairDecision{Version: 1, Phase: "object", Digest: hex.EncodeToString(digest[:]), Operation: state.Operation, Source: source, Floor: state.Floor}
	if err = l.deadline(); err != nil {
		return err
	}
	if _, err = l.ExchangePair(m, sending); err != nil {
		return err
	}
	buf := make([]byte, transport.MaxPayloadSize)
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
			f, e := l.Reader.ReadFrame()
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
		pos += int64(len(block))
	}
	if !sending {
		if err = t.Staging.Truncate(t.Size); err != nil {
			return err
		}
		if err = t.Staging.Sync(); err != nil {
			return err
		}
		h.Reset()
		if err = l.hashRange(local, h, t.Size); err != nil {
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
		if err = l.check(); err != nil {
			return err
		}
		if err = t.Publish(ctx); err != nil {
			return err
		}
	}
	m.Phase = "stored"
	if err = l.raw.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return err
	}
	_, err = l.ExchangePair(m, !sending)
	return err
}

func (l *pairLink) hashRange(r io.ReaderAt, h hash.Hash, size int64) error {
	for off := int64(0); off < size; {
		if err := l.check(); err != nil {
			return err
		}
		n := min(int64(1<<20), size-off)
		if _, err := io.CopyN(h, io.NewSectionReader(r, off, n), n); err != nil {
			return err
		}
		off += n
	}
	return nil
}
