package residentagent

import (
	"os"
	"strconv"
	"strings"

	"github.com/0disoft/krasis/internal/productlog"
)

type linuxCPU struct{ busy, total uint64 }
type linuxDisk struct{ ops, millis uint64 }

func readCPU(data string) (c linuxCPU) {
	line, _, _ := strings.Cut(data, "\n")
	fields := strings.Fields(line)
	if len(fields) < 9 || fields[0] != "cpu" {
		return linuxCPU{}
	}
	// guest and guest_nice are already included in user and nice.
	for i, v := range fields[1:9] {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return linuxCPU{}
		}
		c.total += n
		if i != 3 && i != 4 {
			c.busy += n
		}
	}
	return c
}

func readMemory(data string) (uint8, bool) {
	var total, available uint64
	var known bool
	for line := range strings.SplitSeq(data, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || f[2] != "kB" {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			total, _ = strconv.ParseUint(f[1], 10, 64)
		case "MemAvailable:":
			var err error
			available, err = strconv.ParseUint(f[1], 10, 64)
			known = err == nil
		}
	}
	if !known || total == 0 || available > total {
		return 0, false
	}
	return uint8(100 * (total - available) / total), true
}

// Sample whole physical block devices, excluding partitions and stacked
// devices. Names remain process-local and are never included in diagnostics.
func readDisks(data string, devices map[string]bool) map[string]linuxDisk {
	out := make(map[string]linuxDisk)
	for line := range strings.SplitSeq(data, "\n") {
		f := strings.Fields(line)
		if len(f) < 11 || !devices[f[2]] {
			continue
		}
		r, a := strconv.ParseUint(f[3], 10, 64)
		rt, b := strconv.ParseUint(f[6], 10, 64)
		w, c := strconv.ParseUint(f[7], 10, 64)
		wt, d := strconv.ParseUint(f[10], 10, 64)
		if a == nil && b == nil && c == nil && d == nil {
			out[f[2]] = linuxDisk{r + w, rt + wt}
		}
	}
	return out
}

func diskMean(prev, cur map[string]linuxDisk) (uint64, bool) {
	var ops, ms uint64
	for name, v := range cur {
		p, ok := prev[name]
		if !ok || v.ops <= p.ops || v.millis < p.millis {
			continue
		}
		ops += v.ops - p.ops
		ms += v.millis - p.millis
	}
	if ops == 0 {
		return 0, false
	}
	return ms * 1000 / ops, true
}

func newHostSampler() (func() productlog.HostLoad, func()) {
	devices := make(map[string]bool)
	entries, _ := os.ReadDir("/sys/block")
	for _, entry := range entries {
		if _, err := os.Stat("/sys/block/" + entry.Name() + "/device"); err == nil {
			devices[entry.Name()] = true
		}
	}
	var prev linuxCPU
	var disks map[string]linuxDisk
	return func() (h productlog.HostLoad) {
		stat, _ := os.ReadFile("/proc/stat")
		c := readCPU(string(stat))
		if prev.total > 0 && c.total > prev.total && c.busy >= prev.busy && c.busy-prev.busy <= c.total-prev.total {
			h.CPUPercent, h.CPUKnown = uint8((c.busy-prev.busy)*100/(c.total-prev.total)), true
		}
		prev = c
		mem, _ := os.ReadFile("/proc/meminfo")
		h.MemoryPercent, h.MemoryKnown = readMemory(string(mem))
		data, _ := os.ReadFile("/proc/diskstats")
		current := readDisks(string(data), devices)
		h.DiskMicros, h.DiskKnown = diskMean(disks, current)
		disks = current
		return h
	}, func() {}
}
