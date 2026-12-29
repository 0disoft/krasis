//go:build (linux || windows) && go1.27 && goexperiment.jsonv2

package clipboardshelf

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"io"
)

func decodeShelfJSON(r io.Reader, doc *document) error {
	// Keep v1 field semantics but skip its whole-document pre-scan.
	// Callers discard partial results and report ErrInvalid on any error.
	return jsonv2.UnmarshalRead(r, doc, json.DefaultOptionsV1(),
		json.ReportErrorsWithLegacySemantics(false), jsonv2.RejectUnknownMembers(true))
}

func encodeShelfJSON(w io.Writer, doc *document) error {
	return jsonv2.MarshalWrite(w, doc, json.DefaultOptionsV1())
}
