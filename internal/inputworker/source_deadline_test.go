package inputworker

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"testing/synctest"
	"time"
)

func TestCaptureWorkerReadyBudget(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		parent, reply, elapsed time.Duration
		write                  bool
	}{
		{"cold console", time.Minute, 6 * time.Second, 6 * time.Second, false},
		{"caller deadline", time.Second, 0, time.Second, false},
		{"missing worker", time.Minute, 0, 15 * time.Second, false},
		{"blocked lease write", time.Minute, 0, 5 * time.Second, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, b := net.Pipe()
				defer a.Close()
				defer b.Close()
				parent, stop := context.WithTimeout(t.Context(), tc.parent)
				defer stop()
				ctx, cancel := context.WithTimeout(parent, sourceReadyTimeout)
				defer cancel()
				if err := setSourceStartupDeadlines(ctx, a); err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				if tc.reply > 0 {
					go func() { time.Sleep(tc.reply); _, _ = b.Write(readyFrame[:]) }()
				}
				var err error
				if tc.write {
					_, err = a.Write([]byte{1})
				} else {
					var retired bool
					_, retired, err = readSourceStartup(a, Binding{1})
					if retired {
						t.Fatal("unexpected retirement")
					}
				}
				if time.Since(start) != tc.elapsed || (tc.reply > 0 && err != nil) || (tc.reply == 0 && !errors.Is(err, os.ErrDeadlineExceeded)) {
					t.Fatal(time.Since(start), err)
				}
			})
		})
	}
}
