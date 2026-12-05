package productlog

import "testing"

func TestDesktopInputMonitorEventsAreAllowed(t *testing.T) {
	for _, code := range []string{"desktop_input_monitor_unavailable", "desktop_input_monitor_recovered", "desktop_input_monitor_reconnecting"} {
		if !allowed[code] {
			t.Errorf("fixed desktop input monitor event %q missing", code)
		}
	}
}
