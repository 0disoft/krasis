package appsettings

import "testing"

func TestMonitorPreferences(t *testing.T) {
	base := t.TempDir()
	if v, err := MonitorSlot(base, "TOP"); err != nil || v != "" {
		t.Fatal(v, err)
	}
	if err := SetMonitorSlot(base, "TOP", "LEFT"); err != nil {
		t.Fatal(err)
	}
	if err := SetMonitorSlot(base, "RIGHT", "BOTTOM"); err != nil {
		t.Fatal(err)
	}
	if err := SetMonitorSlot(base, "RIGHT", "LEFT"); err == nil {
		t.Fatal("internal seam")
	}
	if err := SetMonitorSlot(base, "TOP", ""); err != nil {
		t.Fatal(err)
	}
	if v, err := MonitorSlot(base, "TOP"); err != nil || v != "" {
		t.Fatal(v, err)
	}
	if v, err := MonitorSlot(base, "RIGHT"); err != nil || v != "BOTTOM" {
		t.Fatal(v, err)
	}
}
