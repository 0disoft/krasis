package peerupdate

import (
	"context"
	"encoding/binary"
	"errors"
	"image"
	"math/bits"
)

var ErrClipboardDIB = errors.New("invalid or unsupported clipboard DIB")

// DecodeClipboardDIB decodes the bounded packed Windows clipboard format.
// A BI_RGB high byte is reserved, not alpha. BI_BITFIELDS may supply an
// explicit alpha mask in the extended header.
func DecodeClipboardDIB(ctx context.Context, data []byte) (*image.NRGBA, error) {
	return decodeClipboardDIB(ctx, data, false)
}

// DecodeOwnedClipboardDIB may reuse and modify the input's pixel bytes, even
// on cancellation. The caller must own the buffer and must not use it as DIB
// again. The returned image may alias it.
func DecodeOwnedClipboardDIB(ctx context.Context, data []byte) (*image.NRGBA, error) {
	return decodeClipboardDIB(ctx, data, true)
}

func decodeClipboardDIB(ctx context.Context, data []byte, owned bool) (*image.NRGBA, error) {
	layout, ok := clipboardDIBLayout(data)
	if !ok {
		return nil, ErrClipboardDIB
	}
	var masks [4]dibChannel
	if layout.bitfields {
		if layout.bits != 32 {
			return nil, ErrClipboardDIB
		}
		var used uint32
		for i := range masks {
			if i == 3 && layout.header == 40 {
				break // BITMAPINFOHEADER has three masks, never four.
			}
			mask := binary.LittleEndian.Uint32(data[40+4*i : 44+4*i])
			if i == 3 && mask == 0 {
				break
			}
			shift := bits.TrailingZeros32(mask)
			limit := mask >> shift
			if mask == 0 || mask&used != 0 || limit&(limit+1) != 0 {
				return nil, ErrClipboardDIB
			}
			masks[i] = dibChannel{mask: mask, shift: shift, limit: uint64(limit)}
			used |= mask
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Common Windows V4/V5 bitfields already use byte-aligned BGRA.
	// Keep custom masks on the scaling path below.
	bgra := layout.bitfields && masks[0].mask == 0x00ff0000 && masks[1].mask == 0xff00 &&
		masks[2].mask == 0xff && (masks[3].mask == 0 || masks[3].mask == 0xff000000)
	bounds := image.Rect(0, 0, layout.width, layout.height)
	var out *image.NRGBA
	if owned && layout.bits == 32 {
		// Packed 32-bit rows already have the stride and size of NRGBA.
		end := layout.offset + layout.stride*layout.height
		pixels := data[layout.offset:end:end]
		if !layout.topDown && layout.height > 1 {
			if !layout.bitfields || bgra {
				if err := flipAndConvertBGRA(ctx, pixels, layout.stride, layout.height, masks[3].mask); err != nil {
					return nil, err
				}
				return &image.NRGBA{Pix: pixels, Stride: layout.stride, Rect: bounds}, nil
			}
			if err := flipDIBRows(ctx, pixels, layout.stride, layout.height); err != nil {
				return nil, err
			}
		}
		layout.topDown = true
		out = &image.NRGBA{Pix: pixels, Stride: layout.stride, Rect: bounds}
	} else {
		out = image.NewNRGBA(bounds)
	}
	for y := 0; y < layout.height; y++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := y
		if !layout.topDown {
			row = layout.height - 1 - y
		}
		start := layout.offset + row*layout.stride
		src := data[start : start+layout.stride]
		dst := out.Pix[y*out.Stride : (y+1)*out.Stride]
		if bgra {
			for i := 0; i < len(dst); i += 4 {
				alpha := byte(255)
				if masks[3].mask != 0 {
					alpha = src[i+3]
				}
				dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], alpha
			}
			continue
		}
		for x := 0; x < layout.width; x++ {
			i, o := x*(layout.bits/8), x*4
			if !layout.bitfields {
				dst[o], dst[o+1], dst[o+2], dst[o+3] = src[i+2], src[i+1], src[i], 255
				continue
			}
			pixel := binary.LittleEndian.Uint32(src[i : i+4])
			for k, channel := range masks {
				dst[o+k] = channel.byte(pixel)
			}
		}
	}
	return out, nil
}

// Swap bottom-up rows and convert BGRA to NRGBA in the same pass.
func flipAndConvertBGRA(ctx context.Context, pixels []byte, stride, height int, alphaMask uint32) error {
	opaque := uint32(0xff000000) &^ alphaMask
	convert := func(pixel uint32) uint32 {
		// Little-endian AARRGGBB becomes AABBGGRR.
		return bits.RotateLeft32(bits.ReverseBytes32(pixel), -8) | opaque
	}
	for top, bottom := 0, height-1; top <= bottom; top, bottom = top+1, bottom-1 {
		if err := ctx.Err(); err != nil {
			return err
		}
		a := pixels[top*stride : (top+1)*stride]
		b := pixels[bottom*stride : (bottom+1)*stride]
		for i := 0; i < stride; i += 4 {
			// Load both before writing because the middle row aliases itself.
			x := binary.LittleEndian.Uint32(a[i : i+4])
			y := binary.LittleEndian.Uint32(b[i : i+4])
			binary.LittleEndian.PutUint32(a[i:i+4], convert(y))
			binary.LittleEndian.PutUint32(b[i:i+4], convert(x))
		}
	}
	return nil
}

func flipDIBRows(ctx context.Context, pixels []byte, stride, height int) error {
	scratch := make([]byte, stride)
	for top, bottom := 0, height-1; top < bottom; top, bottom = top+1, bottom-1 {
		if err := ctx.Err(); err != nil {
			return err
		}
		a := pixels[top*stride : (top+1)*stride]
		b := pixels[bottom*stride : (bottom+1)*stride]
		copy(scratch, a)
		copy(a, b)
		copy(b, scratch)
	}
	return nil
}

type dibChannel struct {
	mask  uint32
	shift int
	limit uint64
}

func (c dibChannel) byte(pixel uint32) byte {
	if c.mask == 0 {
		return 255 // An absent alpha mask means opaque pixels.
	}
	sample := uint64((pixel & c.mask) >> c.shift)
	if c.limit == 255 {
		return byte(sample) // An eight-bit channel already spans the output range.
	}
	return byte((sample*255 + c.limit/2) / c.limit)
}
