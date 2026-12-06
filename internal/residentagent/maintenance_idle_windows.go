//go:build windows

package residentagent

import (
	"context"
	"math"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (e *desktopIdleEvidence) watch(ctx context.Context) {
	lastInput := windows.NewLazySystemDLL("user32.dll").NewProc("GetLastInputInfo")
	tickCount := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount")
	if lastInput.Find() != nil || tickCount.Find() != nil {
		return
	}
	e.run(ctx, func(context.Context) (time.Duration, bool) {
		data := struct{ size, tick uint32 }{size: 8}
		ok, _, _ := lastInput.Call(uintptr(unsafe.Pointer(&data)))
		now, _, _ := tickCount.Call()
		elapsed := uint32(now) - data.tick
		// A recent input tick can be ahead of GetTickCount. Treat that as
		// unknown instead of calling it several weeks of inactivity.
		if ok == 0 || elapsed > math.MaxInt32 {
			return 0, false
		}
		return time.Duration(elapsed) * time.Millisecond, true
	})
}
