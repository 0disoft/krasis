//go:build linux && desktop

package workspacehost

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type presentationProbe struct {
	visible, focused bool
	calls            string
}

func (p *presentationProbe) IsVisible() bool          { return p.visible }
func (p *presentationProbe) IsFocused() bool          { return p.focused }
func (p *presentationProbe) Hide() application.Window { p.calls += "hide "; return nil }
func (p *presentationProbe) Show() application.Window { p.calls += "show"; return nil }

func TestPresentWorkspaceRemapsOnlyBackgroundPeerOpen(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	peer := []string{"/usr/lib/krasis/krasis", "--peer-open"}
	for _, c := range []struct {
		name, session, desktop string
		args                   []string
		visible, focused       bool
		want                   string
	}{
		{"behind", "wayland", "ubuntu:GNOME", peer, true, false, "hide show"},
		{"focused", "wayland", "GNOME", peer, true, true, "show"},
		{"hidden", "wayland", "GNOME", peer, false, false, "show"},
		{"tray", "wayland", "GNOME", nil, true, false, "show"},
		{"recovery", "wayland", "GNOME", peer[:1], true, false, "show"},
		{"package", "wayland", "GNOME", []string{"krasis", "--package-resume"}, true, false, "show"},
		{"other desktop", "wayland", "KDE", peer, true, false, "show"},
		{"x11", "x11", "GNOME", peer, true, false, "show"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_SESSION_TYPE", c.session)
			t.Setenv("XDG_CURRENT_DESKTOP", c.desktop)
			p := &presentationProbe{visible: c.visible, focused: c.focused}
			presentWorkspace(p, c.args)
			if p.calls != c.want {
				t.Fatalf("got %q, want %q", p.calls, c.want)
			}
		})
	}
}
