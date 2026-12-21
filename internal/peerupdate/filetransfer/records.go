package filetransfer

import (
	"encoding/json"
	"io"
)

const CheckpointSize = 1 << 20

// VerifiedOffset is shared by durable checkpoints and live acknowledgements.
// The final chunk need not fill the entire block.
func VerifiedOffset(offset, size, block int64) bool {
	return block > 0 && offset >= 0 && offset <= size && (offset == size || offset%block == 0)
}

func DecodeRecord(r io.Reader, limit int64, dst any) bool {
	body := &io.LimitedReader{R: r, N: limit + 1}
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst) == nil && decoder.Decode(new(any)) == io.EOF && body.N > 0
}
