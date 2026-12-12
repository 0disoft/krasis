package residentagent

import (
	"context"
	"net"
	"os"
	"time"
)

func (o *Operations) watchAPT(ctx context.Context, socket string) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, err := os.Stat(socket); err != nil || !o.aptIdle() {
				continue
			}
			d := net.Dialer{Timeout: 250 * time.Millisecond}
			if conn, err := d.DialContext(ctx, "unix", socket); err == nil {
				conn.Close()
			}
		}
	}
}
