package winlifecycle

import (
	"context"
	"github.com/0disoft/krasis/internal/agentlifecycle"
)

func watchRecovery(ctx context.Context, wake func()) {
	monitor, err := StartMonitor()
	if err != nil {
		return
	}
	defer monitor.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case <-monitor.Done():
			return
		case event, ok := <-monitor.Events():
			if !ok {
				return
			}
			if event == agentlifecycle.EventResume || event == agentlifecycle.EventDesktopSwitch {
				wake()
			}
		}
	}
}
