package wininput

import (
	"github.com/0disoft/krasis/internal/control"
	"golang.org/x/sys/windows"
	"unsafe"
)

var explorerWindowFromPoint = user32.NewProc("WindowFromPoint")
var explorerClass = user32.NewProc("GetClassNameW")

func explorerWindowClass(hwnd uintptr) string {
	var buf [128]uint16
	n, _, _ := explorerClass.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

// Require the shell folder view beneath the cursor and its foreground Explorer
// frame. Tab strips, navigation trees, the desktop and file dialogs pass through.
func explorerViewAtCursor() uintptr {
	var pos point
	if ok, _, _ := callGetCursorPos(&pos); ok == 0 {
		return 0
	}
	var hwnd uintptr
	if unsafe.Sizeof(hwnd) == 8 {
		hwnd, _, _ = explorerWindowFromPoint.Call(uintptr(uint64(uint32(pos.X)) | uint64(uint32(pos.Y))<<32))
	} else {
		hwnd, _, _ = explorerWindowFromPoint.Call(uintptr(pos.X), uintptr(pos.Y))
	}
	foreground, _, _ := procGetProtectedForeground.Call()
	if foreground == 0 || hwnd == 0 {
		return 0
	}
	root, _, _ := contextGetAncestor.Call(hwnd, 2)
	if root != foreground || explorerWindowClass(root) != "CabinetWClass" {
		return 0
	}
	for hwnd != 0 && hwnd != root {
		if explorerWindowClass(hwnd) == "SHELLDLL_DefView" {
			return hwnd
		}
		hwnd, _, _ = contextGetAncestor.Call(hwnd, 1)
	}
	return 0
}

func (a *InputAdapter) explorerButton(token control.PressedToken, down bool) bool {
	if a == nil || a.returns == nil {
		return false
	}
	s := a.returns
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.armed {
		return false
	}
	if token.Kind != control.PressedMouseButton || token.Code != MouseButtonMiddle {
		if down {
			s.scroll.cancel()
		}
		return false
	}
	var view uintptr
	if down && s.scroll.window == 0 {
		view = explorerViewAtCursor()
	}
	consumed := s.scroll.middle(view, down)
	if consumed && s.scroll.window != 0 && s.scroll.indicatorDone == nil {
		done := make(chan struct{})
		s.scroll.indicatorDone = done
		go showExplorerIndicator(s, done)
	}
	return consumed
}
func (a *InputAdapter) explorerMotion(dy int32) (int32, bool) {
	s := a.returns
	if s == nil {
		return 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.armed || s.scroll.window == 0 {
		return 0, false
	}
	return s.scroll.motion(explorerViewAtCursor(), dy)
}
