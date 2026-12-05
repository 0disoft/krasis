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
