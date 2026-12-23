package residentagent

import (
	"math"
	"unsafe"

	"github.com/0disoft/krasis/internal/productlog"
	"golang.org/x/sys/windows"
)

// PDH needs two collections for a mean. English paths also work on localized
// Windows. Missing providers or invalid samples leave disk latency unknown.
func diskSampler() (func() (uint64, bool), func()) {
	dll := windows.NewLazySystemDLL("pdh.dll")
	open := dll.NewProc("PdhOpenQueryW")
	add := dll.NewProc("PdhAddEnglishCounterW")
	collect := dll.NewProc("PdhCollectQueryData")
	format := dll.NewProc("PdhGetFormattedCounterValue")
	closeQuery := dll.NewProc("PdhCloseQuery")
	unknown := func() (uint64, bool) { return 0, false }
	if open.Find() != nil || add.Find() != nil || collect.Find() != nil || format.Find() != nil || closeQuery.Find() != nil {
		return unknown, func() {}
	}
	var query, counter uintptr
	if status, _, _ := open.Call(0, 0, uintptr(unsafe.Pointer(&query))); status != 0 {
		return unknown, func() {}
	}
	closeHost := func() { closeQuery.Call(query) }
	path, _ := windows.UTF16PtrFromString(`\PhysicalDisk(_Total)\Avg. Disk sec/Transfer`)
	if status, _, _ := add.Call(query, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&counter))); status != 0 {
		return unknown, closeHost
	}
	primed := false
	return func() (uint64, bool) {
		status, _, _ := collect.Call(query)
		ready := primed
		primed = status == 0
		if !primed || !ready {
			return 0, false
		}
		var value struct {
			status, pad uint32
			seconds     float64
		}
		const pdhFmtDouble = 0x200
		status, _, _ = format.Call(counter, pdhFmtDouble, 0, uintptr(unsafe.Pointer(&value)))
		us := value.seconds * 1e6
		if status != 0 || value.status > 1 || math.IsNaN(us) || us < 0 || us >= float64(^uint64(0)) {
			return 0, false
		}
		return uint64(us), true
	}, closeHost
}

func newHostSampler() (func() productlog.HostLoad, func()) {
	memory := windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")
	disk, closeHost := diskSampler()
	var prev gcOSCounters
	return func() (h productlog.HostLoad) {
		current := processGCOSCounters()
		os := gcOSInterval(prev, current)
		prev = current
		if os.SystemKnown && os.SystemTotalMicros > 0 {
			h.CPUPercent, h.CPUKnown = uint8(os.SystemBusyMicros*100/os.SystemTotalMicros), true
		}
		var m struct {
			length, load uint32
			counters     [7]uint64
		}
		m.length = uint32(unsafe.Sizeof(m))
		if memory.Find() == nil {
			ok, _, _ := memory.Call(uintptr(unsafe.Pointer(&m)))
			if ok != 0 && m.load <= 100 {
				h.MemoryPercent, h.MemoryKnown = uint8(m.load), true
			}
		}
		h.DiskMicros, h.DiskKnown = disk()
		return h
	}, closeHost
}
