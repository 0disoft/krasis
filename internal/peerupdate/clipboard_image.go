package peerupdate

import (
	"bytes"
	"encoding/binary"
	"image/png"
)

const MaxClipboardImageBytes = 40 << 20

// ValidClipboardImage accepts only bounded, ordinary PNG or uncompressed DIB
// pixels. It is checked before either forwarding or installing peer content.
func ValidClipboardImage(format string, data []byte) bool {
	if len(data) == 0 || len(data) > MaxClipboardImageBytes {
		return false
	}
	switch format {
	case "png":
		config, err := png.DecodeConfig(bytes.NewReader(data))
		return err == nil && config.Width > 0 && config.Height > 0 &&
			int64(config.Width)*int64(config.Height) <= 10_000_000
	case "dib":
		_, ok := clipboardDIBLayout(data)
		return ok
	default:
		return false
	}
}

type dibLayout struct {
	header, width, height int
	topDown               bool
	bits                  int
	bitfields             bool
	stride, offset        int
}

func clipboardDIBLayout(data []byte) (dibLayout, bool) {
	if len(data) > MaxClipboardImageBytes {
		return dibLayout{}, false
	}
	if len(data) < 40 {
		return dibLayout{}, false
	}
	header := binary.LittleEndian.Uint32(data[:4])
	if header != 40 && header != 108 && header != 124 || int(header) > len(data) {
		return dibLayout{}, false
	}
	width := int32(binary.LittleEndian.Uint32(data[4:8]))
	height := int32(binary.LittleEndian.Uint32(data[8:12]))
	planes := binary.LittleEndian.Uint16(data[12:14])
	bits := binary.LittleEndian.Uint16(data[14:16])
	compression := binary.LittleEndian.Uint32(data[16:20])
	if width <= 0 || height == 0 || height == -1<<31 || planes != 1 ||
		(bits != 24 && bits != 32) || (compression != 0 && compression != 3) {
		return dibLayout{}, false
	}
	rows := int64(height)
	if rows < 0 {
		rows = -rows
	}
	if int64(width)*rows > 10_000_000 {
		return dibLayout{}, false
	}
	stride := ((int64(width)*int64(bits) + 31) / 32) * 4
	offset := int64(header)
	if header == 40 && compression == 3 {
		offset += 12 // RGB masks follow BITMAPINFOHEADER.
	}
	// A packed clipboard DIB stores RGBQUAD palette entries before
	// its pixels, including for 24- and 32-bit true-color images.
	offset += 4 * int64(binary.LittleEndian.Uint32(data[32:36]))
	pixelBytes := stride * rows
	declaredBytes := int64(binary.LittleEndian.Uint32(data[20:24]))
	if declaredBytes != 0 && declaredBytes < pixelBytes {
		return dibLayout{}, false
	}
	// Windows can synthesize CF_DIBV5 from a legacy CF_DIB by copying
	// its three bit masks into the V5 header without removing the legacy
	// copy in front of the pixels. Recognize that exact opaque sRGB layout
	// rather than interpreting the duplicate masks as the first pixels.
	if header == 124 && bits == 32 && compression == 3 && offset == 124 &&
		declaredBytes == pixelBytes && int64(len(data)) == offset+12+pixelBytes &&
		binary.LittleEndian.Uint32(data[40:44]) == 0x00ff0000 &&
		binary.LittleEndian.Uint32(data[44:48]) == 0x0000ff00 &&
		binary.LittleEndian.Uint32(data[48:52]) == 0x000000ff &&
		binary.LittleEndian.Uint32(data[52:56]) == 0 &&
		binary.LittleEndian.Uint32(data[56:60]) == 0x73524742 &&
		bytes.Equal(data[40:52], data[124:136]) {
		offset += 12
	}
	pixelEnd := offset + max(pixelBytes, declaredBytes)
	if pixelEnd > int64(len(data)) {
		return dibLayout{}, false
	}
	if header == 124 {
		const profileLinked = 0x4c494e4b   // PROFILE_LINKED
		const profileEmbedded = 0x4d424544 // PROFILE_EMBEDDED
		switch binary.LittleEndian.Uint32(data[56:60]) {
		case profileLinked:
			return dibLayout{}, false // Shared images may not refer to a profile file.
		case profileEmbedded:
			start := int64(binary.LittleEndian.Uint32(data[112:116]))
			size := int64(binary.LittleEndian.Uint32(data[116:120]))
			if start < pixelEnd || size <= 0 || start+size > int64(len(data)) {
				return dibLayout{}, false
			}
		}
	}
	return dibLayout{header: int(header), width: int(width), height: int(rows), topDown: height < 0, bits: int(bits), bitfields: compression == 3, stride: int(stride), offset: int(offset)}, true
}
