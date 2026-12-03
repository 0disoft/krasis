package wininput

import (
	"golang.org/x/sys/windows"
	"runtime"
	"time"
	"unsafe"
)

// Display a scroll glyph beside the cursor without replacing a system cursor.
// The layered, click-through window cannot acquire focus or intercept input.
func showExplorerIndicator(state *returnBoundaryState, done chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	glyph, _ := windows.UTF16PtrFromString("↕")
	const style = 0x80000000 | 0x00800000 | 0x201            // popup, border, centered static text
	const exStyle = 0x08000000 | 0x80000 | 0x80 | 0x20 | 0x8 // no-activate, layered, tool, transparent, topmost
	hwnd, _, _ := procCreateWindowExW.Call(exStyle, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(glyph)), style, 0, 0, 22, 24, 0, 0, 0, 0)
	if hwnd == 0 {
		return
	}
	defer procDestroyWindow.Call(hwnd)
	alpha := user32.NewProc("SetLayeredWindowAttributes")
	if ok, _, _ := alpha.Call(hwnd, 0, 244, 2); ok == 0 {
		return
	}
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		default:
		}
		view := explorerViewAtCursor()
		state.mu.Lock()
		if state.scroll.indicatorDone != done {
			state.mu.Unlock()
			return
		}
		if view != state.scroll.window || !state.armed {
			state.scroll.cancel()
			state.mu.Unlock()
			return
		}
		state.mu.Unlock()
		var pos point
		if ok, _, _ := callGetCursorPos(&pos); ok == 0 {
			return
		}
		x, y := pos.X+16, pos.Y+10
		if x+22 >= systemMetric(smXVIRTUALSCREEN)+systemMetric(smCXVIRTUALSCREEN) {
			x = pos.X - 25
		}
		if y+24 >= systemMetric(smYVIRTUALSCREEN)+systemMetric(smCYVIRTUALSCREEN) {
			y = pos.Y - 27
		}
		procSetWindowPosSourceCapture.Call(hwnd, ^uintptr(0), uintptr(x), uintptr(y), 22, 24, 0x50) // show without activation
		var msg message
		for {
			ok, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), hwnd, 0, 0, 1)
			if ok == 0 {
				break
			}
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
		select {
		case <-done:
			return
		case <-tick.C:
		}
	}
}
