//go:build linux

package residentagent

import (
	"context"
	"math"
	"time"

	"github.com/godbus/dbus/v5"
)

func (e *desktopIdleEvidence) watch(ctx context.Context) {
	bus, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return
	}
	defer bus.Close()
	monitor := bus.Object("org.gnome.Mutter.IdleMonitor", "/org/gnome/Mutter/IdleMonitor/Core")
	e.run(ctx, func(parent context.Context) (time.Duration, bool) {
		call, cancel := context.WithTimeout(parent, 350*time.Millisecond)
		defer cancel()
		var millis uint64
		err := monitor.CallWithContext(call, "org.gnome.Mutter.IdleMonitor.GetIdletime", 0).Store(&millis)
		if err != nil || millis > uint64(math.MaxInt64/int64(time.Millisecond)) {
			return 0, false
		}
		return time.Duration(millis) * time.Millisecond, true
	})
}
