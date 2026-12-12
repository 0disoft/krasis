// Package payload defines the content rules shared by local shelf items and
// one-time peer offers. It has no dependency on storage or transport.
package payload

import (
	"bytes"
	"image/png"
	"strings"
	"unicode/utf8"
)

const (
	MaxTextBytes = 64 << 10
	MaxPNGBytes  = 8 << 20
	maxPixels    = 8 << 20
)

func ValidText(text string) bool {
	return len(text) <= MaxTextBytes && utf8.ValidString(text) && !strings.ContainsRune(text, 0) && strings.TrimSpace(text) != ""
}

// ValidPNGHeader is sufficient when reopening previously validated items.
func ValidPNGHeader(data []byte) bool {
	if len(data) == 0 || len(data) > MaxPNGBytes {
		return false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	return err == nil && cfg.Height > 0 && cfg.Width > 0 && cfg.Width <= maxPixels/cfg.Height
}

func ValidPNG(data []byte) bool {
	if !ValidPNGHeader(data) {
		return false
	}
	_, err := png.Decode(bytes.NewReader(data))
	return err == nil
}
