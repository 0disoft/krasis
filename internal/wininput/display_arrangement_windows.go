//go:build windows

package wininput

import (
	"syscall"
	"unsafe"

	"github.com/0disoft/krasis/internal/control"
)

type nativeMonitorRect struct{ left, top, right, bottom int32 }

type monitorEnumeration struct {
	rects [2]control.MonitorRect
	dpi   [2]uint32
	count int
}

var (
	enumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	getDPIForMonitor    = syscall.NewLazyDLL("shcore.dll").NewProc("GetDpiForMonitor")
	collectMonitor      = syscall.NewCallback(collectDisplayMonitor)
)

func collectDisplayMonitor(monitor, _ uintptr, rect *nativeMonitorRect, found *monitorEnumeration) uintptr {
	if rect == nil || found.count >= len(found.rects) {
		return 0
	}
	var xDPI, yDPI uint32
	hr, _, _ := getDPIForMonitor.Call(monitor, 0, uintptr(unsafe.Pointer(&xDPI)), uintptr(unsafe.Pointer(&yDPI)))
	width, height := int64(rect.right)-int64(rect.left), int64(rect.bottom)-int64(rect.top)
	if hr != 0 || xDPI == 0 || xDPI != yDPI || width <= 0 || width > 32767 || height <= 0 || height > 32767 {
		return 0
	}
	found.rects[found.count] = control.MonitorRect{Left: rect.left, Top: rect.top, Width: int32(width), Height: int32(height)}
	found.dpi[found.count] = xDPI
	found.count++
	return 1
}

func PreviewDisplayGeometry(edge control.ScreenEdge) DisplayGeometry {
	return MonitorGeometry(edge, "")
}
func MonitorGeometry(edge, slot control.ScreenEdge) DisplayGeometry {
	if systemMetric(smCMONITORS) != 2 || getDPIForMonitor.Find() != nil || enumDisplayMonitors.Find() != nil {
		return DisplayGeometry{}
	}
	var found monitorEnumeration
	ok, _, _ := enumDisplayMonitors.Call(0, 0, collectMonitor, uintptr(unsafe.Pointer(&found)))
	if ok == 0 || found.count != len(found.rects) {
		return DisplayGeometry{}
	}
	a, b := found.rects[0], found.rects[1]
	if a.Left > b.Left || a.Left == b.Left && a.Top > b.Top {
		found.rects[0], found.rects[1] = b, a
		found.dpi[0], found.dpi[1] = found.dpi[1], found.dpi[0]
	}
	index, valid := control.SelectMonitorEdge(found.rects, edge, slot)
	if !valid {
		return DisplayGeometry{}
	}
	return dualDisplayGeometry(found.rects, index, found.dpi)
}
