package linuxclipboard

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"math/rand/v2"
	"testing"

	"github.com/0disoft/krasis/internal/peerupdate"
)

// High entropy stresses the PNG output buffer. Clone the owned DIB outside
// the timer, as the real local API has already allocated that buffer.
func BenchmarkClipboardPasteImage(b *testing.B) {
	const width, height = 3840, 2160
	pixels := image.NewNRGBA(image.Rect(0, 0, width, height))
	rng := rand.NewPCG(1, 2)
	for i := 0; i < len(pixels.Pix); i += 8 {
		binary.LittleEndian.PutUint64(pixels.Pix[i:], rng.Uint64())
	}
	var encoded bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&encoded, pixels); err != nil {
		b.Fatal(err)
	}
	for _, format := range []string{"png", "dib"} {
		b.Run(format, func(b *testing.B) {
			v := peerupdate.ClipboardValue{ID: testReceipt, Format: format, Data: encoded.Bytes()}
			if format == "dib" {
				v.Data = make([]byte, 124+len(pixels.Pix))
				for i, n := range map[int]uint32{0: 124, 4: width, 8: height, 12: 32<<16 | 1, 16: 3, 40: 0xff0000, 44: 0xff00, 48: 0xff, 52: 0xff000000} {
					binary.LittleEndian.PutUint32(v.Data[i:], n)
				}
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(v.Data)))
			for b.Loop() {
				if format == "dib" {
					b.StopTimer()
					copy(v.Data[124:], pixels.Pix)
					b.StartTimer()
				}
				result, err := prepareIncomingValue(b.Context(), v)
				if err != nil || result.Format != "png" || len(result.Data) == 0 {
					b.Fatal(err)
				}
			}
		})
	}
}
