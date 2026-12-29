//go:build (linux || windows) && (!go1.27 || !goexperiment.jsonv2)

package clipboardshelf

import (
	"encoding/json"
	"io"
)

func decodeShelfJSON(r io.Reader, doc *document) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(doc); err != nil || dec.Decode(new(any)) != io.EOF {
		return ErrInvalid
	}
	return nil
}
