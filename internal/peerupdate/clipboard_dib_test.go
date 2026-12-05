package peerupdate

import (
	"context"
	"encoding/binary"
	"errors"
	"image/color"
	"testing"
)

func dibHeader(header int, width, height int32, bpp uint16, compression uint32) []byte {
	b := make([]byte, header)
	binary.LittleEndian.PutUint32(b, uint32(header))
	binary.LittleEndian.PutUint32(b[4:], uint32(width))
	binary.LittleEndian.PutUint32(b[8:], uint32(height))
	binary.LittleEndian.PutUint16(b[12:], 1)
	binary.LittleEndian.PutUint16(b[14:], bpp)
	binary.LittleEndian.PutUint32(b[16:], compression)
	return b
}

func TestDecodeClipboardDIBPixels(t *testing.T) {
	padded := dibHeader(40, 1, 2, 24, 0)
	binary.LittleEndian.PutUint32(padded[32:], 1)
	padded = append(padded, 0, 0, 0, 0, 30, 20, 10, 99, 60, 50, 40, 88)
	reserved := append(dibHeader(40, 1, -2, 32, 0), 60, 50, 40, 0, 30, 20, 10, 124)
	fields := dibHeader(124, 1, -1, 32, 3)
	for i, mask := range []uint32{0x000003ff, 0x000ffc00, 0x3ff00000, 0xc0000000} {
		binary.LittleEndian.PutUint32(fields[40+i*4:], mask)
	}
	fields = binary.LittleEndian.AppendUint32(fields, 0x80000000|1023<<20|512<<10|3)
	for _, tc := range []struct {
		name string
		data []byte
		want []color.NRGBA
	}{
		{"bottomUp24WithPaddingAndPalette", padded, []color.NRGBA{{R: 40, G: 50, B: 60, A: 255}, {R: 10, G: 20, B: 30, A: 255}}},
		{"topDown32IgnoresReservedByte", reserved, []color.NRGBA{{R: 40, G: 50, B: 60, A: 255}, {R: 10, G: 20, B: 30, A: 255}}},
		{"bitfieldsScaleAndPreserveAlpha", fields, []color.NRGBA{{R: 1, G: 128, B: 255, A: 170}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeClipboardDIB(t.Context(), tc.data)
			if err != nil || got.Bounds().Dx() != 1 || got.Bounds().Dy() != len(tc.want) {
				t.Fatalf("valid DIB did not decode: %v", err)
			}
			for y, want := range tc.want {
				if pixel := got.NRGBAAt(0, y); pixel != want {
					t.Errorf("pixel (0,%d) = %v, want %v", y, pixel, want)
				}
			}
		})
	}
}

func TestDecodeClipboardDIBRejectsInvalidLayoutAndMasks(t *testing.T) {
	fields := append(dibHeader(40, 1, 1, 32, 3), make([]byte, 16)...)
	for i, mask := range []uint32{0xff0000, 0xff00, 0xff} {
		binary.LittleEndian.PutUint32(fields[40+i*4:], mask)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := DecodeClipboardDIB(ctx, fields); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled decode: %v", err)
	}
	if _, err := DecodeClipboardDIB(t.Context(), fields[:len(fields)-1]); !errors.Is(err, ErrClipboardDIB) {
		t.Fatalf("truncated pixels: %v", err)
	}
	for _, mask := range []uint32{0, 0xff, 0xf0f000} {
		binary.LittleEndian.PutUint32(fields[40:], mask)
		if _, err := DecodeClipboardDIB(t.Context(), fields); !errors.Is(err, ErrClipboardDIB) {
			t.Fatalf("invalid mask %#x: %v", mask, err)
		}
	}
}
