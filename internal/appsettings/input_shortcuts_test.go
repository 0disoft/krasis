package appsettings

import (
	"maps"
	"strings"
	"testing"
)

func TestInputShortcutSettings(t *testing.T) {
	base := t.TempDir()
	if keys, err := LoadInputShortcuts(base); err != nil || len(keys) != 0 {
		t.Fatal(keys, err)
	}
	id := strings.Repeat("a", 64)
	keys := InputShortcuts{"1": id, "3": strings.Repeat("b", 64)}
	if err := SaveInputShortcuts(base, keys); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []InputShortcuts{nil, {"0": id}, {"Home": id}, {"1": id, "2": id}, {"3": "alias"}, {"1": id, "2": strings.Repeat("b", 64), "3": strings.Repeat("c", 64), "4": strings.Repeat("d", 64)}} {
		if err := SaveInputShortcuts(base, bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if got, err := LoadInputShortcuts(base); err != nil || !maps.Equal(keys, got) {
		t.Fatal(got, err)
	}
}
