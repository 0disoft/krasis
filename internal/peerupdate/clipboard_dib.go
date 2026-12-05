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
	out := image.NewNRGBA(image.Rect(0, 0, layout.width, layout.height))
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
	return byte((sample*255 + c.limit/2) / c.limit)
}
