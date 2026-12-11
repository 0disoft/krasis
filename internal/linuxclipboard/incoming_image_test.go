package linuxclipboard

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/png"
	"testing"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestWindowsDIBFirstValueBecomesLinuxPNGAndAcknowledgesOriginalReceipt(t *testing.T) {
	p, a, n := setupPump(t)
	data := make([]byte, 44)
	binary.LittleEndian.PutUint32(data, 40)
	binary.LittleEndian.PutUint32(data[4:], 1)
	binary.LittleEndian.PutUint32(data[8:], 1)
	binary.LittleEndian.PutUint16(data[12:], 1)
	binary.LittleEndian.PutUint16(data[14:], 32)
	copy(data[40:], []byte{14, 89, 193, 0})
	a.send = func(r localapi.ClipboardRequest) (localapi.ClipboardResult, error) {
		if r.Ack != "" {
			return localapi.ClipboardResult{Code: "ok"}, nil
		}
		return localapi.ClipboardResult{Code: "ok", Value: peerupdate.ClipboardValue{ID: testReceipt, Format: "dib", Data: data}}, nil
	}
	if err := p.step(t.Context(), a, n); err != nil {
		t.Fatal(err)
	}
	if n.writes != 1 || len(a.requests) != 2 || a.requests[1].Ack != testReceipt {
		t.Fatalf("received image did not apply and ACK exactly once: %d writes, %d requests", n.writes, len(a.requests))
	}
	v := n.value
	if v.ID != testReceipt || v.Format != "png" {
		t.Fatalf("wrong native image representation: %s", v.Format)
	}
	img, err := png.Decode(bytes.NewReader(v.Data))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.NRGBAModel.Convert(img.At(0, 0)); got != (color.NRGBA{R: 193, G: 89, B: 14, A: 255}) {
		t.Fatalf("wrong pixel: %v", got)
	}
}

// Measures conversion ahead of the first native selection write. It excludes
// transfer, the desktop portal, and the paste target.
func BenchmarkPrepareIncomingDIB(b *testing.B) {
	for _, size := range []struct {
		name          string
		width, height int
		header        int
	}{
		{"1080p", 1920, 1080, 40},
		{"2160p", 3840, 2160, 40},
		{"2160p-V5-bitfields", 3840, 2160, 124},
	} {
		b.Run(size.name, func(b *testing.B) {
			header := size.header
			data := make([]byte, header+size.width*size.height*4)
			binary.LittleEndian.PutUint32(data, uint32(header))
			binary.LittleEndian.PutUint32(data[4:], uint32(size.width))
			binary.LittleEndian.PutUint32(data[8:], uint32(size.height))
			binary.LittleEndian.PutUint16(data[12:], 1)
			binary.LittleEndian.PutUint16(data[14:], 32)
			if header == 124 {
				binary.LittleEndian.PutUint32(data[16:], 3)
				binary.LittleEndian.PutUint32(data[40:], 0x00ff0000)
				binary.LittleEndian.PutUint32(data[44:], 0x0000ff00)
				binary.LittleEndian.PutUint32(data[48:], 0x000000ff)
			}
			v := peerupdate.ClipboardValue{ID: testReceipt, Format: "dib", Data: data}
			ctx := b.Context()
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			// Each clipboard response owns fresh bytes. Restore the consumed
			// pixel data outside the measurement used for conversion.
			for b.Loop() {
				b.StopTimer()
				for y := 0; y < size.height; y++ {
					for x := 0; x < size.width; x++ {
						pixel := data[header+(y*size.width+x)*4:][:4]
						pixel[0], pixel[1], pixel[2], pixel[3] = byte(x>>2), byte(y>>2), byte((x+y)>>3), 0
					}
				}
				b.StartTimer()
				result, err := prepareIncomingValue(ctx, v)
				if err != nil || result.Format != "png" || result.ID != v.ID || len(result.Data) == 0 {
					b.Fatal("conversion failed", err)
				}
			}
		})
	}
}
