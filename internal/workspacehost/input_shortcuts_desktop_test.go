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

type secondConflictRegistry struct {
	testRegistry
	attempts int
}

func (r *secondConflictRegistry) Register(key string, f func()) error {
	r.attempts++
	if r.attempts == 2 {
		return errors.New("second registration failed")
	}
	return r.testRegistry.Register(key, f)
}

func TestShortcutPartialRegistrationRollback(t *testing.T) {
	var s inputShortcuts
	keys := testRegistry{}
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	var got string
	emit := func(id string) { got = id }
	if !s.install(keys, appsettings.InputShortcuts{"1": a}, func() error { return nil }, emit) {
		t.Fatal("initial registration failed")
	}
	next := appsettings.InputShortcuts{"2": a, "3": b}
	reg := &secondConflictRegistry{testRegistry: keys}
	if s.install(reg, next, func() error {
		t.Fatal("persisted incomplete registration")
		return nil
	}, emit) || reg.attempts != 2 {
		t.Fatalf("expected conflict after one new binding, attempts=%d", reg.attempts)
	}
	if len(keys) != 2 || keys["Ctrl+Alt+1"] == nil || keys["Ctrl+Alt+Home"] == nil {
		t.Fatal("rollback changed the original key set")
	}
	keys["Ctrl+Alt+1"]()
	if got != a {
		t.Fatal("original shortcut no longer switches to its peer")
	}
	keys["Ctrl+Alt+Home"]()
	if got != "LOCAL" {
		t.Fatal("local return shortcut lost after rollback")
	}
	if !s.install(reg, next, func() error { return nil }, emit) {
		t.Fatal("retry failed")
	}
	for key, want := range next {
		fire := keys["Ctrl+Alt+"+key]
		if fire == nil {
			t.Fatalf("retry skipped key %s", key)
		}
		got = ""
		fire()
		if got != want {
			t.Fatalf("wrong target on retry for key %s", key)
		}
	}
}

type releaseFailureRegistry struct {
	testRegistry
	failed bool
}

func (r *releaseFailureRegistry) Unregister(key string) error {
	// Wails drops the callback before the OS reports the release failure.
	delete(r.testRegistry, key)
	r.failed = true
	return errors.New("OS release failed")
}

func TestShortcutRebindAfterReleaseFailure(t *testing.T) {
	var s inputShortcuts
	reg := &releaseFailureRegistry{testRegistry: testRegistry{}}
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	var got string
	emit := func(id string) { got = id }
	persist := func() error { return nil }
	const key = "Ctrl+Alt+1"
	if !s.install(reg, appsettings.InputShortcuts{"1": a, "2": b}, persist, emit) {
		t.Fatal("initial registration failed")
	}
	late := reg.testRegistry[key]
	if !s.install(reg, appsettings.InputShortcuts{"2": b}, persist, emit) || !reg.failed || reg.testRegistry[key] != nil {
		t.Fatal("expected committed removal despite OS release error")
	}
	late()
	if got != "" {
		t.Fatal("removed shortcut still emits a target")
	}
	if !s.install(reg, appsettings.InputShortcuts{"1": b, "2": a}, persist, emit) {
		t.Fatal("could not reassign removed key")
	}
	fire := reg.testRegistry[key]
	if fire == nil {
		t.Fatal("failed release left a stale registration without a callback")
	}
	fire()
	if got != b {
		t.Fatal("reassigned shortcut did not reach the new peer")
	}
}
