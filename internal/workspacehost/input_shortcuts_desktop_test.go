//go:build desktop && (windows || linux)

package workspacehost

import (
	"errors"
	"github.com/0disoft/krasis/internal/appsettings"
	"strings"
	"testing"
)

type testRegistry map[string]func()

func (r testRegistry) Register(key string, f func()) error {
	if key == "Ctrl+Alt+9" {
		return errors.New("conflict")
	}
	r[key] = f
	return nil
}
func (r testRegistry) Unregister(key string) error { delete(r, key); return nil }

func TestShortcutActivationAndRollback(t *testing.T) {
	var s inputShortcuts
	r := testRegistry{}
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	got := ""
	emit := func(id string) { got = id }
	ok := func() error { return nil }
	if !s.install(r, appsettings.InputShortcuts{"1": a}, ok, emit) {
		t.Fatal("first")
	}
	old := r["Ctrl+Alt+1"]
	old()
	if got != a {
		t.Fatal(got)
	}
	r["Ctrl+Alt+Home"]()
	if got != "LOCAL" {
		t.Fatal(got)
	}
	if s.install(r, appsettings.InputShortcuts{"2": a, "9": b}, ok, emit) || len(r) != 2 {
		t.Fatal("partial bind")
	}
	if s.install(r, appsettings.InputShortcuts{"2": b}, func() error { return errors.New("disk") }, emit) || len(r) != 2 {
		t.Fatal("partial write")
	}
	old()
	if got != a {
		t.Fatal("lost previous binding")
	}
	if !s.install(r, appsettings.InputShortcuts{"1": b}, ok, emit) {
		t.Fatal("rebind")
	}
	old()
	if got != b {
		t.Fatal(got)
	}
	if !s.install(r, appsettings.InputShortcuts{}, ok, emit) || len(r) != 0 {
		t.Fatal("unbind")
	}
	got = ""
	old()
	if got != "" {
		t.Fatal("late activation")
	}
}
