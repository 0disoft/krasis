package appsettings

import (
	"errors"
	"os"
)

const inputShortcutsName = "input-shortcuts.json"

// Keys are unmodified digit suffixes. The desktop supplies Ctrl+Alt and
// reserves Home for returning local. An empty map opts out of registration.
type InputShortcuts map[string]string

func (keys InputShortcuts) Valid() bool {
	if keys == nil || len(keys) > 3 {
		return false
	}
	seen := map[string]bool{}
	for digit, peer := range keys {
		if len(digit) != 1 || digit[0] < '1' || digit[0] > '9' || !validGroupPeer(peer) || seen[peer] {
			return false
		}
		seen[peer] = true
	}
	return true
}

func LoadInputShortcuts(base string) (InputShortcuts, error) {
	var keys InputShortcuts
	err := read(base, inputShortcutsName, &keys)
	if errors.Is(err, os.ErrNotExist) {
		return InputShortcuts{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !keys.Valid() {
		return nil, errInvalidDocument
	}
	return keys, nil
}

func SaveInputShortcuts(base string, keys InputShortcuts) error {
	if !keys.Valid() {
		return errInvalidDocument
	}
	lock, err := LockPreferences(base)
	if err != nil {
		return err
	}
	defer lock.Close()
	return write(base, inputShortcutsName, keys)
}

func ShelfShortcut(base string) bool {
	var enabled bool
	return read(base, "shelf-shortcut.json", &enabled) == nil && enabled
}
func SaveShelfShortcut(base string, enabled bool) error {
	lock, err := LockPreferences(base)
	if err != nil {
		return err
	}
	defer lock.Close()
	return write(base, "shelf-shortcut.json", enabled)
}

// Only implicit switches to other peers are affected. Always retain
// explicit selection, the active pair's edge, and emergency return.
func ShortcutOnly(base string) bool {
	var enabled bool
	err := read(base, "shortcut-only.json", &enabled)
	return enabled || err != nil && !errors.Is(err, os.ErrNotExist)
}

func SaveShortcutOnly(base string, enabled bool) error {
	lock, err := LockPreferences(base)
	if err != nil {
		return err
	}
	defer lock.Close()
	if enabled {
		keys, err := LoadInputShortcuts(base)
		if err != nil || len(keys) == 0 {
			return errInvalidDocument
		}
	}
	return write(base, "shortcut-only.json", enabled)
}
