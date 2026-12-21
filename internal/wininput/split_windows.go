package wininput

import (
	"context"
	"syscall"
	"unsafe"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

type splitMonitorInfo struct {
	fullscreenMonitorInfo
	Device [32]uint16
}
type splitDevice struct {
	Size        uint32
	Name        [32]uint16
	Description [128]uint16
	Flags       uint32
	ID, Key     [128]uint16
}
type splitEnumeration struct {
	screens [16]v1.Screen
	count   int
}

var (
	splitCallback = syscall.NewCallback(collectSplitMonitor)
	splitDevices  = user32.NewProc("EnumDisplayDevicesW")
	splitSettings = user32.NewProc("EnumDisplaySettingsW")
)

func collectSplitMonitor(handle, _ uintptr, r *nativeMonitorRect, out *splitEnumeration) uintptr {
	if r == nil || out.count >= len(out.screens) {
		return 0
	}
	info := splitMonitorInfo{}
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := fullscreenGetMonitorInfo.Call(handle, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return 0
	}

	mode := displayMode{Size: uint16(unsafe.Sizeof(displayMode{}))}
	if ok, _, _ := splitSettings.Call(uintptr(unsafe.Pointer(&info.Device[0])), 0xffffffff, uintptr(unsafe.Pointer(&mode))); ok == 0 || mode.Display[2] > 3 {
		return 0
	}
	dev := splitDevice{}
	dev.Size = uint32(unsafe.Sizeof(dev))
	if ok, _, _ := splitDevices.Call(uintptr(unsafe.Pointer(&info.Device[0])), 0, uintptr(unsafe.Pointer(&dev)), 1); ok == 0 || dev.ID[0] == 0 {
		return 0
	}
	second := splitDevice{Size: dev.Size}
	if ok, _, _ := splitDevices.Call(uintptr(unsafe.Pointer(&info.Device[0])), 1, uintptr(unsafe.Pointer(&second)), 1); ok != 0 {
		return 0
	}
	var x, y uint32
	if hr, _, _ := getDPIForMonitor.Call(handle, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y))); hr != 0 || x == 0 || x != y {
		return 0
	}
	rect := control.MonitorRect{Left: r.left, Top: r.top, Width: r.right - r.left, Height: r.bottom - r.top}
	if uint32(rect.Width) != mode.Width || uint32(rect.Height) != mode.Height {
		return 0
	}
	s := v1.Screen{Physical: v1.SeedID("windows", syscall.UTF16ToString(dev.ID[:])), Stamp: uint64(handle), Rect: rect, ScaleMilli: (x*1000 + 48) / 96, Rotation: uint16(mode.Display[2] * 90)}
	if !s.Valid() {
		return 0
	}
	out.screens[out.count] = s
	out.count++
	return 1
}

func (*Platform) SplitScreens(ctx context.Context) ([]v1.Screen, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if getDPIForMonitor.Find() != nil || enumDisplayMonitors.Find() != nil {
		return nil, ErrDisplayGeometryChanged
	}
	before := CurrentDisplayGeometry()
	var out splitEnumeration
	ok, _, _ := enumDisplayMonitors.Call(0, 0, splitCallback, uintptr(unsafe.Pointer(&out)))
	if ok == 0 || out.count == 0 || ctx.Err() != nil || before != CurrentDisplayGeometry() || !matchesDesktop(before, out.screens[:out.count]) {
		return nil, ErrDisplayGeometryChanged
	}
	return out.screens[:out.count], nil
}
