//go:build desktop && (windows || linux)

package workspacehost

import (
	"maps"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type ShortcutResult struct {
	Only bool                       `json:"only"`
	Code string                     `json:"code"`
	Keys appsettings.InputShortcuts `json:"keys"`
}

type shortcutRegistry interface {
	Register(string, func()) error
	Unregister(string) error
}

type inputShortcuts struct {
	shelf      atomic.Bool
	showShelf  func()
	mu         sync.Mutex
	registered map[string]bool
	active     atomic.Pointer[appsettings.InputShortcuts]
}

// Keep the previous bindings live until every new key is reserved and the
// preference write has succeeded. Late callbacks resolve the current mapping.
func (s *inputShortcuts) install(reg shortcutRegistry, keys appsettings.InputShortcuts, persist func() error, emit func(string)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !keys.Valid() {
		return false
	}
	next := maps.Clone(keys)
	if len(next) > 0 {
		next["Home"] = "LOCAL"
	}
	if s.registered == nil {
		s.registered = map[string]bool{}
	}
	release := func(key string) {
		// Wails removes its callback before attempting the OS release.
		// A failed release must not count as a working registration later.
		_ = reg.Unregister("Ctrl+Alt+" + key)
		delete(s.registered, key)
	}
	var added []string
	rollback := func() {
		for _, key := range added {
			release(key)
		}
	}
	for key := range next {
		if s.registered[key] {
			continue
		}
		if err := reg.Register("Ctrl+Alt+"+key, func() {
			if current := s.active.Load(); current != nil {
				if target := (*current)[key]; target != "" {
					emit(target)
				}
			}
		}); err != nil {
			rollback()
			return false
		}
		added = append(added, key)
		s.registered[key] = true
	}
	if persist() != nil {
		rollback()
		return false
	}
	s.active.Store(&next)
	for key := range s.registered {
		if next[key] == "" {
			release(key)
		}
	}
	return true
}

func (s *WorkspaceService) InputShortcuts() ShortcutResult {
	keys, err := appsettings.LoadInputShortcuts(s.base)
	if err != nil {
		return ShortcutResult{Code: "unavailable"}
	}
	return s.applyShortcuts(keys, false)
}

func (s *WorkspaceService) SetInputShortcuts(keys appsettings.InputShortcuts) ShortcutResult {
	if !keys.Valid() {
		return ShortcutResult{Code: "invalid"}
	}
	peers := map[string]string{}
	for _, id := range keys {
		peers[id] = ""
	}
	if code := s.checkWorkspaceMembers(peers); code != "" {
		return ShortcutResult{Code: code}
	}
	return s.applyShortcuts(keys, true)
}

func (s *WorkspaceService) applyShortcuts(keys appsettings.InputShortcuts, save bool) ShortcutResult {
	result := ShortcutResult{Code: "unavailable", Keys: keys, Only: appsettings.ShortcutOnly(s.base)}
	app := application.Get()
	if !s.live() || app == nil || app.GlobalShortcut == nil {
		return result
	}
	if !s.shortcuts.install(app.GlobalShortcut, keys, func() error {
		if save {
			if len(keys) == 0 && appsettings.ShortcutOnly(s.base) {
				return os.ErrInvalid
			}
			return appsettings.SaveInputShortcuts(s.base, keys)
		}
		return nil
	}, func(target string) {
		if s.ctx.Err() == nil {
			app.Event.Emit("krasis:input-shortcut", target)
		}
	}) {
		return result
	}
	result.Code = "ok"
	if runtime.GOOS == "linux" && len(keys) > 0 && (strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland") || os.Getenv("WAYLAND_DISPLAY") != "") {
		result.Code = "portal"
	}
	return result
}

// The OS binding only opens the shelf. It never reads or publishes a payload.
func (s *WorkspaceService) ShelfShortcut() string {
	return s.shelfBinding(false, false)
}
func (s *WorkspaceService) SetShelfShortcut(enabled bool) string {
	return s.shelfBinding(enabled, true)
}
func (s *WorkspaceService) shelfBinding(enabled, save bool) string {
	const key = "Ctrl+Shift+Y"
	app := application.Get()
	if !s.live() || app == nil || app.GlobalShortcut == nil || s.shortcuts.showShelf == nil {
		return "unavailable"
	}
	state := &s.shortcuts
	state.mu.Lock()
	defer state.mu.Unlock()
	if !save {
		enabled = appsettings.ShelfShortcut(s.base)
	}
	added := enabled && !state.shelf.Load()
	if added {
		if err := app.GlobalShortcut.Register(key, func() {
			application.InvokeAsync(func() {
				if state.shelf.Load() && s.ctx.Err() == nil {
					state.showShelf()
				}
			})
		}); err != nil {
			return "unavailable"
		}
	}
	if save && appsettings.SaveShelfShortcut(s.base, enabled) != nil {
		if added {
			_ = app.GlobalShortcut.Unregister(key)
		}
		return "unavailable"
	}
	if state.shelf.Swap(enabled) && !enabled {
		_ = app.GlobalShortcut.Unregister(key)
	}
	if !enabled {
		return "off"
	}
	if runtime.GOOS == "linux" && (strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland") || os.Getenv("WAYLAND_DISPLAY") != "") {
		return "portal"
	}
	return "ok"
}

func (s *WorkspaceService) SetShortcutOnly(enabled bool) bool {
	if !s.live() {
		return false
	}
	s.shortcuts.mu.Lock()
	defer s.shortcuts.mu.Unlock()
	if enabled && s.shortcuts.active.Load() == nil {
		return false
	}
	return appsettings.SaveShortcutOnly(s.base, enabled) == nil
}
