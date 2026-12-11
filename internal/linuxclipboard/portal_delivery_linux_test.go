package linuxclipboard

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"io"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/godbus/dbus/v5"
)

const pngMIME = "image/png"

func (f *portalFixture) SetSelection(path dbus.ObjectPath, opts options) *dbus.Error {
	if path != fixtureSession || f.onSetSelection == nil {
		return dbus.NewError("org.test.Invalid", nil)
	}
	return f.onSetSelection()
}

func (f *portalFixture) SelectionWrite(path dbus.ObjectPath, serial uint32) (dbus.UnixFD, *dbus.Error) {
	if path != fixtureSession || f.selectionWrite < 0 {
		return -1, dbus.NewError("org.test.Invalid", nil)
	}
	return f.selectionWrite, nil
}

func (f *portalFixture) SelectionWriteDone(path dbus.ObjectPath, serial uint32, success bool) *dbus.Error {
	if path != fixtureSession || f.writeDone == nil {
		return dbus.NewError("org.test.Invalid", nil)
	}
	select {
	case f.writeDone <- success:
		return nil
	default:
		return dbus.NewError("org.test.UnexpectedCompletion", nil)
	}
}

func TestPortalReportsFailedTransferAfterWriteDeadline(t *testing.T) {
	f := &portalFixture{writeDone: make(chan bool, 1)}
	ctx := newPortalFixture(t, 2, f)
	p, err := openPortal(ctx, privateTokenRoot(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()

	expired, cancel := context.WithDeadline(p.ctx, time.Now().Add(-time.Second))
	defer cancel()
	p.transfer(expired, textMime, 1, peerupdate.ClipboardValue{ID: testReceipt, Text: "timed out"})

	if waitPortalWriteDone(t, ctx, f) {
		t.Fatal("timed-out clipboard write was reported as successful")
	}
	if err := p.ctx.Err(); err != nil {
		t.Fatalf("a timed-out paste closed the clipboard session: %v", err)
	}
}

func TestPortalFirstImagePasteSurvivesQueuedOwnerChange(t *testing.T) {
	t.Run("PNG", func(t *testing.T) { testPortalFirstImagePaste(t, false) })
	t.Run("Windows DIB", func(t *testing.T) { testPortalFirstImagePaste(t, true) })
}

func testPortalFirstImagePaste(t *testing.T, windowsDIB bool) {
	t.Helper()
	f := &portalFixture{writeDone: make(chan bool, 2)}
	ctx := newPortalFixture(t, 2, f)
	p, err := openPortal(ctx, privateTokenRoot(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	f.selectionWrite = dbus.UnixFD(w.Fd())
	f.onSetSelection = func() *dbus.Error {
		// A previous owner notification can be pending while the synchronous
		// SetSelection is in flight. Follow it with this session's claim.
		if err := f.ownerChange(false, "text/plain"); err != nil {
			return dbus.MakeFailedError(err)
		}
		if err := f.ownerChange(true, pngMIME); err != nil {
			return dbus.MakeFailedError(err)
		}
		return nil
	}

	var encoded bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 220, 160))
	random := rand.New(rand.NewPCG(2119, 3013))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = byte(random.Uint32())
		img.Pix[i+1] = byte(random.Uint32())
		img.Pix[i+2] = byte(random.Uint32())
		img.Pix[i+3] = 255
	}
	value := peerupdate.ClipboardValue{ID: strings.Repeat("a", 32), Format: "png"}
	if windowsDIB {
		bounds := img.Bounds()
		const header = 40
		packed := make([]byte, header+len(img.Pix))
		binary.LittleEndian.PutUint32(packed, header)
		binary.LittleEndian.PutUint32(packed[4:], uint32(bounds.Dx()))
		binary.LittleEndian.PutUint32(packed[8:], uint32(bounds.Dy()))
		binary.LittleEndian.PutUint16(packed[12:], 1)
		binary.LittleEndian.PutUint16(packed[14:], 32)
		for y := range bounds.Dy() {
			for x := range bounds.Dx() {
				pixel := img.NRGBAAt(x, y)
				offset := header + (bounds.Dy()-1-y)*img.Stride + x*4
				packed[offset], packed[offset+1], packed[offset+2] = pixel.B, pixel.G, pixel.R
			}
		}
		value.Format, value.Data = "dib", packed
		value, err = prepareIncomingValue(ctx, value)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		if err := png.Encode(&encoded, img); err != nil {
			t.Fatal(err)
		}
		value.Data = encoded.Bytes()
	}
	if len(value.Data) <= 65536 {
		t.Fatal("image must exceed a typical clipboard pipe buffer")
	}
	o, _ := p.observe(ctx)
	if _, err := p.write(ctx, o.revision, value); err != nil {
		t.Fatal(err)
	}

	decoded := make(chan []byte, 1)
	go func() {
		data, _ := io.ReadAll(r)
		decoded <- data
	}()
	if err := f.conn.Emit(portalPath, clip+"SelectionTransfer", fixtureSession, pngMIME, uint32(1)); err != nil {
		t.Fatal(err)
	}
	if !waitPortalWriteDone(t, ctx, f) {
		t.Fatal("first native paste failed after both owner signals")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case data := <-decoded:
		if !bytes.Equal(data, value.Data) {
			t.Fatalf("first paste got %d bytes, want %d", len(data), len(value.Data))
		}
		pasted, err := png.Decode(bytes.NewReader(data))
		if err != nil || pasted.Bounds() != img.Bounds() {
			t.Fatalf("first pasted image could not be decoded: %v", err)
		}
		for y := range img.Bounds().Dy() {
			for x := range img.Bounds().Dx() {
				if color.NRGBAModel.Convert(pasted.At(x, y)) != img.NRGBAAt(x, y) {
					t.Fatalf("pasted pixel changed at (%d, %d)", x, y)
				}
			}
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	// A genuinely later local copy still supersedes the published image.
	if err := f.ownerChange(false, pngMIME); err != nil {
		t.Fatal(err)
	}
	if err := f.conn.Emit(portalPath, clip+"SelectionTransfer", fixtureSession, pngMIME, uint32(2)); err != nil {
		t.Fatal(err)
	}
	if waitPortalWriteDone(t, ctx, f) {
		t.Fatal("superseded remote image was served")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.obs.owned || p.selection.ID != "" {
		t.Fatal("superseded remote payload remains available")
	}
}

func (f *portalFixture) ownerChange(owned bool, mime string) error {
	return f.conn.Emit(portalPath, clip+"SelectionOwnerChanged", fixtureSession, options{
		"mime_types": dbus.MakeVariant([]string{mime}), "session_is_owner": dbus.MakeVariant(owned),
	})
}

func waitPortalWriteDone(t *testing.T, ctx context.Context, f *portalFixture) bool {
	t.Helper()
	select {
	case success := <-f.writeDone:
		return success
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		return false
	}
}
