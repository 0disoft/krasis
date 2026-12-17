package appsettings

import (
	"strings"
	"testing"
)

func TestShortcutOnlyRequiresBindings(t *testing.T) {
	base := t.TempDir()
	if ShortcutOnly(base) || SaveShortcutOnly(base, true) == nil {
		t.Fatal("no bindings")
	}
	if SaveInputShortcuts(base, InputShortcuts{"1": strings.Repeat("b", 64)}) != nil || SaveShortcutOnly(base, true) != nil || !ShortcutOnly(base) {
		t.Fatal("enable")
	}
	if SaveShortcutOnly(base, false) != nil || ShortcutOnly(base) {
		t.Fatal("reset")
	}
}
