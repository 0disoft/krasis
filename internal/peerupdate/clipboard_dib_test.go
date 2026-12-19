package peerupdate

import (
	"bytes"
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
	upsideDown := append(dibHeader(40, 1, 2, 32, 0), 30, 20, 10, 124, 60, 50, 40, 0)
	fields := dibHeader(124, 1, -1, 32, 3)
	for i, mask := range []uint32{0x000003ff, 0x000ffc00, 0x3ff00000, 0xc0000000} {
		binary.LittleEndian.PutUint32(fields[40+i*4:], mask)
	}
	fields = binary.LittleEndian.AppendUint32(fields, 0x80000000|1023<<20|512<<10|3)
	eightBitFields := dibHeader(124, 1, -1, 32, 3)
	for i, mask := range []uint32{0x000000ff, 0x00ff0000, 0x0000ff00, 0xff000000} {
		binary.LittleEndian.PutUint32(eightBitFields[40+i*4:], mask)
	}
	eightBitFields = append(eightBitFields, 17, 83, 129, 211)
	for _, tc := range []struct {
		name string
		data []byte
		want []color.NRGBA
	}{
		{"bottomUp24WithPaddingAndPalette", padded, []color.NRGBA{{R: 40, G: 50, B: 60, A: 255}, {R: 10, G: 20, B: 30, A: 255}}},
		{"topDown32IgnoresReservedByte", reserved, []color.NRGBA{{R: 40, G: 50, B: 60, A: 255}, {R: 10, G: 20, B: 30, A: 255}}},
		{"bottomUp32FlipsWithoutASecondFrame", upsideDown, []color.NRGBA{{R: 40, G: 50, B: 60, A: 255}, {R: 10, G: 20, B: 30, A: 255}}},
		{"bitfieldsScaleAndPreserveAlpha", fields, []color.NRGBA{{R: 1, G: 128, B: 255, A: 170}}},
		{"eightBitBitfieldsPreserveOrderAndAlpha", eightBitFields, []color.NRGBA{{R: 17, G: 129, B: 83, A: 211}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copyOfDIB := bytes.Clone(tc.data)
			got, err := DecodeClipboardDIB(t.Context(), tc.data)
			if err != nil || got.Bounds().Dx() != 1 || got.Bounds().Dy() != len(tc.want) {
				t.Fatalf("valid DIB did not decode: %v", err)
			}
			for y, want := range tc.want {
				if pixel := got.NRGBAAt(0, y); pixel != want {
					t.Errorf("pixel (0,%d) = %v, want %v", y, pixel, want)
				}
			}
			if !bytes.Equal(tc.data, copyOfDIB) {
				t.Fatal("borrowed input was modified")
			}
			owned, err := DecodeOwnedClipboardDIB(t.Context(), copyOfDIB)
			if err != nil || owned.Bounds() != got.Bounds() || !bytes.Equal(owned.Pix, got.Pix) {
				t.Fatalf("owned decode differed from borrowed decode: %v", err)
			}
			layout, _ := clipboardDIBLayout(tc.data)
			if layout.bits == 32 && &owned.Pix[0] != &copyOfDIB[layout.offset] {
				t.Fatal("owned 32-bit decoder allocated a separate pixel frame")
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

func TestDecodeWindowsSynthesizedClipboardDIBV5(t *testing.T) {
	header := dibHeader(124, 2, 2, 32, 3)
	binary.LittleEndian.PutUint32(header[20:], 16)
	for i, mask := range []uint32{0x00ff0000, 0x0000ff00, 0x000000ff, 0, 0x73524742} {
		binary.LittleEndian.PutUint32(header[40+i*4:], mask)
	}
	pixels := []byte{
		219, 91, 40, 255, 30, 181, 250, 255, // bottom row
		219, 91, 40, 255, 219, 91, 40, 255, // top row
	}
	for _, tc := range []struct {
		name   string
		prefix []byte
		suffix []byte
	}{
		{"normal inline masks", nil, nil},
		{"normal with unrelated tail bytes", nil, make([]byte, 12)},
		{"Windows synthesized V5 additional legacy masks", header[40:52], nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			packed := append(append([]byte(nil), header...), tc.prefix...)
			packed = append(append(packed, pixels...), tc.suffix...)
			if !ValidClipboardImage("dib", packed) {
				t.Fatal("DIB rejected before transfer")
			}
			got, err := DecodeClipboardDIB(t.Context(), packed)
			if err != nil {
				t.Fatal(err)
			}
			fill := color.NRGBA{40, 91, 219, 255}
			for y := 0; y < 2; y++ {
				for x := 0; x < 2; x++ {
					want := fill
					if x == 1 && y == 1 {
						want = color.NRGBA{250, 181, 30, 255}
					}
					if pixel := got.NRGBAAt(x, y); pixel != want {
						t.Errorf("pixel (%d,%d) = %v, want %v", x, y, pixel, want)
					}
				}
			}
		})
	}
}

func TestStandardBGRAOwnedAndBorrowedPixels(t *testing.T) {
	for _, alpha := range []uint32{0, 0xff000000} {
		for _, owned := range []bool{true, false} {
			data := dibHeader(124, 1, 2, 32, 3)
			for i, v := range []uint32{0xff0000, 0xff00, 0xff, alpha} {
				binary.LittleEndian.PutUint32(data[40+4*i:], v)
			}
			data = append(data, 3, 2, 1, 4, 30, 20, 10, 40)
			original := bytes.Clone(data)
			got, err := decodeClipboardDIB(t.Context(), data, owned)
			if err != nil {
				t.Fatal(err)
			}
			want := []byte{10, 20, 30, 40, 1, 2, 3, 4}
			if alpha == 0 {
				want[3], want[7] = 255, 255
			}
			if !bytes.Equal(got.Pix, want) || !owned && !bytes.Equal(original, data) {
				t.Fatal(owned, alpha, got.Pix)
			}
		}
	}
}

func TestOwnedBottomUpDIBMatchesBorrowedRows(t *testing.T) {
	for _, format := range []struct {
		compression, alpha uint32
	}{{0, 0}, {3, 0}, {3, 0xff000000}} {
		for _, h := range []int32{2, 3, 4, 5} {
			data := dibHeader(124, 7, h, 32, format.compression)
			if format.compression == 3 {
				for i, mask := range []uint32{0xff0000, 0xff00, 0xff, format.alpha} {
					binary.LittleEndian.PutUint32(data[40+i*4:], mask)
				}
			}
			for i := 0; i < 7*int(h)*4; i++ {
				data = append(data, byte(i*37))
			}
			want, err := DecodeClipboardDIB(t.Context(), data)
			if err != nil {
				t.Fatal(err)
			}
			got, err := DecodeOwnedClipboardDIB(t.Context(), data)
			if err != nil || !bytes.Equal(got.Pix, want.Pix) || &got.Pix[0] != &data[124] {
				t.Fatalf("format %+v, height %d: mismatched in-place pixels or error %v", format, h, err)
			}
		}
	}
}

func BenchmarkOwnedBottomUpDIB4K(b *testing.B) {
	for _, name := range []string{"RGB", "BGRA"} {
		b.Run(name, func(b *testing.B) {
			const size = 3840 * 2160 * 4
			data := make([]byte, 124+size)
			copy(data, dibHeader(124, 3840, 2160, 32, 0))
			if name == "BGRA" {
				binary.LittleEndian.PutUint32(data[16:], 3)
				for i, mask := range []uint32{0xff0000, 0xff00, 0xff, 0xff000000} {
					binary.LittleEndian.PutUint32(data[40+i*4:], mask)
				}
			}
			for i := 124; i < len(data); i++ {
				data[i] = byte(i)
			}
			b.SetBytes(size)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := DecodeOwnedClipboardDIB(b.Context(), data); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
