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
		out := boundedSelectionPNG{ctx: ctx}
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, pixels); err != nil {
			return v, err
		}
		v.Format, v.Data = "png", out.data.Bytes()
	}
	return v, validateValue(v)
}

type boundedSelectionPNG struct {
	ctx  context.Context
	data bytes.Buffer
}

func (w *boundedSelectionPNG) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) > peerupdate.MaxClipboardImageBytes-w.data.Len() {
		return 0, ErrTooLarge
	}
	return w.data.Write(p)
}
