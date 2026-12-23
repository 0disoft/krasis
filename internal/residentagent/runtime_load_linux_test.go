package residentagent

import "testing"

func TestLoadLinuxCounters(t *testing.T) {
	if c := readCPU("cpu 10 1 3 80 2 1 1 2 10 1\ncpu0 0"); c.total != 100 || c.busy != 18 {
		t.Fatal(c)
	}
	if c := readCPU("cpu 1 invalid"); c.total != 0 {
		t.Fatal(c)
	}
	if p, ok := readMemory("MemTotal: 100 kB\nMemAvailable: 25 kB"); !ok || p != 75 {
		t.Fatal(p, ok)
	}
	if _, ok := readMemory("MemTotal: 100 kB"); ok {
		t.Fatal("missing memory became measured")
	}
	current := readDisks("8 0 sda 11 0 0 8 5 0 0 6 0 0 0\n8 1 sda1 5 0 0 5 0 0 0 0 0 0 0", map[string]bool{"sda": true})
	if len(current) != 1 {
		t.Fatal(current)
	}
	if us, ok := diskMean(map[string]linuxDisk{"sda": {12, 4}}, current); !ok || us != 2500 {
		t.Fatal(us, ok)
	}
	if _, ok := diskMean(current, current); ok {
		t.Fatal("no transfers became a latency")
	}
	if _, ok := diskMean(current, map[string]linuxDisk{"sda": {1, 1}}); ok {
		t.Fatal("counter reset became a latency")
	}
}
