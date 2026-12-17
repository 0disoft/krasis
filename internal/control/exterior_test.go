package control

import "testing"

func TestExteriorMonitor(t *testing.T) {
	m := []MonitorRect{{0, 0, 100, 100}, {100, 0, 50, 50}, {150, 10, 80, 100}}
	if i, ok := ExteriorMonitor(m, ScreenEdgeRight); !ok || i != 2 {
		t.Fatal(i, ok)
	}
	if _, ok := ExteriorMonitor(m, ScreenEdgeTop); ok {
		t.Fatal("tied top")
	}
	for _, x := range []int32{149, 151} {
		m[2].Left = x
		if _, ok := ExteriorMonitor(m, ScreenEdgeRight); ok {
			t.Fatal(x)
		}
	}
}
