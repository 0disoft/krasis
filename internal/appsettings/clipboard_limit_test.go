package appsettings

import (
	"strings"
	"testing"
)

func TestClipboardCeiling(t *testing.T) {
	base, peer := t.TempDir(), strings.Repeat("a", 64)
	if ClipboardLimit(base, peer) != "all" {
		t.Fatal("legacy")
	}
	if SetClipboardLimit(base, peer, "text") != nil || ClipboardLimit(base, peer) != "text" {
		t.Fatal("persist")
	}
	if AllowsClipboard("text", "ENABLE") || !AllowsClipboard("images", "ENABLE_TEXT_SESSION") || AllowsClipboard("", "ENABLE_IMAGES") || !AllowsClipboard("text", "ENABLE_TEXT_SESSION") {
		t.Fatal("scope escalation")
	}
	if write(base, "clipboard-limit-"+peer+".json", "unknown") != nil || ClipboardLimit(base, peer) != "" {
		t.Fatal("invalid state")
	}
}
