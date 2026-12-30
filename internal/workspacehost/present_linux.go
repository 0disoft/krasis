//go:build linux && desktop

package workspacehost

import (
	"os"
	"strings"

	"github.com/0disoft/krasis/internal/launchrecord"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type workspaceWindow interface {
	IsVisible() bool
	IsFocused() bool
	Hide() application.Window
	Show() application.Window
}

func presentWorkspace(win workspaceWindow, args []string) {
	// GNOME may turn gtk_window_present on an already mapped background
	// surface into an attention notification. Remap the same WebView once,
	// only for an explicit peer open. Do not disturb tray or recovery launches.
	if len(args) == 2 && args[1] == launchrecord.PeerOpenArgument &&
		os.Getenv("WAYLAND_DISPLAY") != "" && strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland") &&
		strings.Contains(":"+strings.ToUpper(os.Getenv("XDG_CURRENT_DESKTOP"))+":", ":GNOME:") &&
		win.IsVisible() && !win.IsFocused() {
		win.Hide()
	}
	// Wails Show already calls gtk_window_present on Linux.
	win.Show()
}
