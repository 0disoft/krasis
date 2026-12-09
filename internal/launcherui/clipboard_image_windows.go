//go:build windows

package launcherui

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"unsafe"

	"github.com/0disoft/krasis/internal/peerupdate"
)

const (
	cfDIB   = 8
	cfHDROP = 15
	cfDIBV5 = 17
)

func clipboardHasFormat(format uintptr) bool {
	v, _, _ := clipUser.NewProc("IsClipboardFormatAvailable").Call(format)
	return v != 0
}

// readClipboardImage also reports whether an image or file format was present.
// That prevents a file path or broken image fallback from being sent as text.
func readClipboardImage(hwnd uintptr) (string, []byte, uintptr, bool, error) {
	if !clipboardDesktopAvailable() {
		return "", nil, 0, false, errClipboardUnavailable
	}
	if ok, _, _ := clipOpen.Call(hwnd); ok == 0 {
		return "", nil, 0, false, errClipboardUnavailable
	}
	defer clipClose.Call()
	sequence := clipboardSequence()
	for _, name := range []string{shelfClipboardMarker, remoteClipboardMarker} {
		format := clipboardFormat(name)
		if format == 0 || clipboardHasFormat(format) {
			return "", nil, sequence, true, errClipboardUnavailable
		}
	}
	if clipboardHasFormat(cfHDROP) {
		return "", nil, sequence, true, errClipboardUnavailable
	}
	pngFormat := clipboardFormat("PNG")
	present := false
	failedFormat, failure := "", errClipboardUnavailable
	for _, item := range []struct {
		format uintptr
		kind   string
	}{{pngFormat, "png"}, {cfDIBV5, "dib"}, {cfDIB, "dib"}} {
		if item.format == 0 || !clipboardHasFormat(item.format) {
			continue
		}
		present = true
		data, err := readClipboardGlobalBytes(item.format)
		if err == nil && peerupdate.ValidClipboardImage(item.kind, data) {
			return item.kind, data, sequence, true, nil
		}
		if failedFormat == "" || errors.Is(err, errClipboardSize) {
			failedFormat = item.kind
			failure = errClipboardUnavailable
			if err != nil {
				failure = err
			}
		}
	}
	return failedFormat, nil, sequence, present, failure
}

func readClipboardGlobalBytes(format uintptr) ([]byte, error) {
	handle, _, _ := clipGet.Call(format)
	if handle == 0 {
		return nil, errClipboardUnavailable
	}
	size, _, _ := clipSize.Call(handle)
	if size > peerupdate.MaxClipboardImageBytes {
		return nil, errClipboardSize
	}
	if size == 0 {
		return nil, errClipboardUnavailable
	}
	pointer, _, _ := clipLock.Call(handle)
	if pointer == 0 {
		return nil, errClipboardUnavailable
	}
	defer clipUnlock.Call(handle)
	data := make([]byte, int(size))
	clipCopy.Call(uintptr(unsafe.Pointer(&data[0])), pointer, size)
	return data, nil
}

func clipboardPNGGlobalDIB(encoded []byte) (uintptr, error) {
	decoded, err := png.Decode(bytes.NewReader(encoded))
	if err != nil {
		return 0, errClipboardUnavailable
	}
	bounds := decoded.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 || int64(width)*int64(height)*4+40 > peerupdate.MaxClipboardImageBytes {
		return 0, errClipboardUnavailable
	}
	size := width * height * 4
	handle, _, _ := clipAlloc.Call(gmemMoveable, uintptr(40+size))
	if handle == 0 {
		return 0, errClipboardUnavailable
	}
	pointer, _, _ := clipLock.Call(handle)
	if pointer == 0 {
		clipFree.Call(handle)
		return 0, errClipboardUnavailable
	}
	defer clipUnlock.Call(handle)
	var dib [40]byte
	binary.LittleEndian.PutUint32(dib[:4], 40)
	binary.LittleEndian.PutUint32(dib[4:8], uint32(width))
	binary.LittleEndian.PutUint32(dib[8:12], uint32(height))
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 32)
	binary.LittleEndian.PutUint32(dib[20:24], uint32(size))
	copyClipboardDIBBytes(pointer, dib[:])
	writeDIBPixels(pointer+40, decoded, bounds)
	return handle, nil
}

func writeDIBPixels(destination uintptr, src image.Image, bounds image.Rectangle) {
	// Batch consecutive DIB rows to amortize the native copy call without
	// allocating an entire second image on the Go heap.
	const blockBytes = 256 << 10
	stride := bounds.Dx() * 4
	rowsPerBlock := min(bounds.Dy(), max(1, blockBytes/stride))
	block := make([]byte, rowsPerBlock*stride)
	rgba, _ := src.(*image.RGBA)
	// RGBA64At preserves the same premultiplication and rounding as drawing
	// to image.RGBA, without boxing the individual pixels.
	rgbaAt := func(x, y int) color.RGBA64 {
		r, g, b, a := src.At(x, y).RGBA()
		return color.RGBA64{R: uint16(r), G: uint16(g), B: uint16(b), A: uint16(a)}
	}
	if rgba64, ok := src.(image.RGBA64Image); ok {
		rgbaAt = rgba64.RGBA64At
	}
	for base := 0; base < bounds.Dy(); base += rowsPerBlock {
		rows := min(rowsPerBlock, bounds.Dy()-base)
		for rowIndex := 0; rowIndex < rows; rowIndex++ {
			y := bounds.Max.Y - 1 - base - rowIndex
			row := block[rowIndex*stride : (rowIndex+1)*stride]
			if rgba != nil {
				start := (y - bounds.Min.Y) * rgba.Stride
				source := rgba.Pix[start : start+stride]
				for i := 0; i < stride; i += 4 {
					in, out := source[i:i+4:i+4], row[i:i+4:i+4]
					out[0], out[1], out[2], out[3] = in[2], in[1], in[0], in[3]
				}
			} else {
				for i := 0; i < stride; i += 4 {
					c := rgbaAt(bounds.Min.X+i/4, y)
					out := row[i : i+4 : i+4]
					out[0], out[1], out[2], out[3] = byte(c.B>>8), byte(c.G>>8), byte(c.R>>8), byte(c.A>>8)
				}
			}
		}
		copyClipboardDIBBytes(destination+uintptr(base*stride), block[:rows*stride])
	}
}

func copyClipboardDIBBytes(destination uintptr, data []byte) {
	clipCopy.Call(destination, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	runtime.KeepAlive(data)
}

func clipboardGlobalBytes(data []byte) (uintptr, error) {
	handle, _, _ := clipAlloc.Call(gmemMoveable, uintptr(len(data)))
	if handle == 0 {
		return 0, errClipboardUnavailable
	}
	pointer, _, _ := clipLock.Call(handle)
	if pointer == 0 {
		clipFree.Call(handle)
		return 0, errClipboardUnavailable
	}
	copyClipboardDIBBytes(pointer, data)
	clipUnlock.Call(handle)
	return handle, nil
}

func writeRemoteClipboardImage(hwnd, expected uintptr, format string, data []byte, id string) (uintptr, error) {
	return writeMarkedClipboardImage(hwnd, expected, format, data, remoteClipboardMarker, id)
}

func writeMarkedClipboardImage(hwnd, expected uintptr, format string, data []byte, markerName, id string) (uintptr, error) {
	if !clipboardDesktopAvailable() || !peerupdate.ValidClipboardImage(format, data) {
		return 0, errClipboardUnavailable
	}
	dibFormat := uintptr(cfDIB)
	if format == "dib" && binary.LittleEndian.Uint32(data[:4]) == 124 {
		dibFormat = cfDIBV5
	}
	type offered struct {
		format uintptr
		handle uintptr
	}
	var handles []offered
	defer func() {
		for _, item := range handles {
			if item.handle != 0 {
				clipFree.Call(item.handle)
			}
		}
	}()
	markerFormat := clipboardFormat(markerName)
	if markerFormat == 0 {
		return 0, errClipboardUnavailable
	}
	marker, err := clipboardGlobalBytes(append([]byte(id), 0))
	if err != nil {
		return 0, err
	}
	handles = append(handles, offered{markerFormat, marker})
	var imageHandle uintptr
	if format == "png" {
		imageHandle, err = clipboardPNGGlobalDIB(data)
	} else {
		imageHandle, err = clipboardGlobalBytes(data)
	}
	if err != nil {
		return 0, err
	}
	handles = append(handles, offered{dibFormat, imageHandle})
	if format == "png" {
		pngFormat := clipboardFormat("PNG")
		if pngFormat == 0 {
			return 0, errClipboardUnavailable
		}
		pngHandle, err := clipboardGlobalBytes(data)
		if err != nil {
			return 0, err
		}
		handles = append(handles, offered{pngFormat, pngHandle})
	}
	if ok, _, _ := clipOpen.Call(hwnd); ok == 0 {
		return 0, errClipboardUnavailable
	}
	defer clipClose.Call()
	if clipboardSequence() != expected {
		return 0, errClipboardUnavailable
	}
	if ok, _, _ := clipEmpty.Call(); ok == 0 {
		return 0, errClipboardUnavailable
	}
	for i := range handles {
		if ok, _, _ := clipSet.Call(handles[i].format, handles[i].handle); ok == 0 {
			return 0, errClipboardUnavailable
		}
		handles[i].handle = 0 // Windows now owns the HGLOBAL.
	}
	return clipboardSequence(), nil
}
