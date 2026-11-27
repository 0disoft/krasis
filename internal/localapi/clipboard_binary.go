package localapi

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/0disoft/krasis/internal/peerupdate"
)

const clipboardBinaryType = "application/vnd.krasis.clipboard.v1"
const clipboardAccept = clipboardBinaryType + ", application/json"
const maxClipboardMetadataBytes = 4096

func clipboardBinaryLimit(format string) int {
	switch format {
	case "files":
		return peerupdate.MaxClipboardFileBytes
	case "png", "dib":
		return peerupdate.MaxClipboardImageBytes
	default:
		return 0
	}
}

// A frame is a big-endian uint32 metadata length, a JSON object with the
// existing clipboard fields, and the raw data. HTTP Content-Length bounds
// the complete frame, so the receiver can allocate the payload exactly once.
func encodeClipboardBinaryHeader(metadata any) ([]byte, error) {
	var header bytes.Buffer
	header.Write([]byte{0, 0, 0, 0})
	if err := json.NewEncoder(&header).Encode(metadata); err != nil {
		return nil, err
	}
	size := header.Len() - 4
	if size > maxClipboardMetadataBytes {
		return nil, errors.New("clipboard metadata exceeds size limit")
	}
	binary.BigEndian.PutUint32(header.Bytes()[:4], uint32(size))
	return header.Bytes(), nil
}

func decodeClipboardBinary(body io.Reader, length int64, metadata any, format func() string) ([]byte, error) {
	if length <= 4 || length > 4+maxClipboardMetadataBytes+peerupdate.MaxClipboardFileBytes {
		return nil, errors.New("invalid clipboard frame length")
	}
	var prefix [4]byte
	if _, err := io.ReadFull(body, prefix[:]); err != nil {
		return nil, err
	}
	size := int64(binary.BigEndian.Uint32(prefix[:]))
	payloadSize := length - 4 - size
	if size == 0 || size > maxClipboardMetadataBytes || payloadSize <= 0 {
		return nil, errors.New("invalid clipboard metadata length")
	}
	metadataBody := &io.LimitedReader{R: body, N: size}
	decoder := json.NewDecoder(metadataBody)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(metadata); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF || metadataBody.N != 0 {
		return nil, errors.New("invalid end of clipboard metadata")
	}
	if payloadSize > int64(clipboardBinaryLimit(format())) {
		return nil, errors.New("invalid clipboard format or payload size")
	}
	data := make([]byte, int(payloadSize))
	if _, err := io.ReadFull(body, data); err != nil {
		return nil, err
	}
	if n, err := io.ReadFull(body, prefix[:1]); n != 0 || err != io.EOF {
		return nil, errors.New("invalid end of clipboard payload")
	}
	return data, nil
}

func writeClipboardBinary(w http.ResponseWriter, header []byte, body *bytes.Reader) {
	w.Header().Set("Content-Type", clipboardBinaryType)
	w.Header().Set("Content-Length", strconv.Itoa(len(header)+body.Len()))
	if _, err := w.Write(header); err == nil {
		_, _ = body.WriteTo(w)
	}
}
