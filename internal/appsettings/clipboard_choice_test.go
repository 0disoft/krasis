package appsettings

import (
	"strings"
	"testing"
)

func TestClipboardChoiceIsLocalToPeer(t *testing.T) {
	base := t.TempDir()
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if RememberClipboardChoice(base, a, "ENABLE_TEXT") != nil || RememberClipboardChoice(base, b, "ENABLE_IMAGES") != nil {
		t.Fatal()
	}
	if RememberClipboardChoice(base, a, "ENABLE_TEXT_SESSION") == nil || ClipboardChoice(base, a) != "text" || ClipboardChoice(base, b) != "images" {
		t.Fatal()
	}
}
