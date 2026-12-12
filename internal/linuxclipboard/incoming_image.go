package linuxclipboard

import (
	"bytes"
	"context"
	"errors"
	"image/png"

	"github.com/0disoft/krasis/internal/peerupdate"
)

// Incoming Windows bitmaps use the existing DIB wire format, but Linux
// selection clients consume PNG. Normalize before assigning native ownership.
// The receipt still identifies the same wire value and its original format.
// The local API client gives this pump exclusive ownership of the response
// bytes. This function consumes the DIB buffer when normalizing it.
func prepareIncomingValue(ctx context.Context, v peerupdate.ClipboardValue) (peerupdate.ClipboardValue, error) {
	if v.Format == "dib" {
		if len(v.Data) > peerupdate.MaxClipboardImageBytes {
			return v, ErrTooLarge
		}
		if v.Text != "" {
			return v, ErrUnsupported
		}
		pixels, err := peerupdate.DecodeOwnedClipboardDIB(ctx, v.Data)
		if errors.Is(err, peerupdate.ErrClipboardDIB) {
			return v, ErrUnsupported
		}
		if err != nil {
			return v, err
		}
		out := boundedSelectionPNG{ctx: ctx, rawSize: len(pixels.Pix)}
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, pixels); err != nil {
			return v, err
		}
		v.Format, v.Data = "png", out.data.Bytes()
	}
	return v, validateValue(v)
}

type boundedSelectionPNG struct {
	ctx     context.Context
	data    bytes.Buffer
	rawSize int
}

func (w *boundedSelectionPNG) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) > peerupdate.MaxClipboardImageBytes-w.data.Len() {
		return 0, ErrTooLarge
	}
	// Avoid repeated full-buffer growth for large, low-compression images.
	// Wait for evidence from the encoder before reserving pixel-sized space.
	if len(p) > w.data.Available() && w.data.Cap() >= max(1<<20, w.rawSize/4) {
		target := min(peerupdate.MaxClipboardImageBytes, w.rawSize+w.rawSize/50)
		if target > w.data.Cap() {
			w.data.Grow(target - w.data.Len())
		}
	}
	return w.data.Write(p)
}
