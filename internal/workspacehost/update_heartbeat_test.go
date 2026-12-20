package workspacehost

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

func TestDesktopHeartbeatWithoutRenderer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var reporter updateReporter
		var agent peerupdate.Manager
		want := peerupdate.DesktopUpdate{App: localapi.AgentGeneration, Installed: localapi.AgentGeneration, Channel: "PREVIEW", Phase: "CURRENT"}
		attempts, inspections := 0, 0
		report := func() {
			reporter.submit(ctx, want.Phase, func(attempt context.Context, inspect bool) bool {
				attempts++
				if _, ok := attempt.Deadline(); !ok {
					t.Error("report has no deadline")
				}
				if inspect {
					inspections++
				}
				if attempts == 3 {
					return false
				}
				agent.ReportDesktopUpdate(want, time.Now())
				return true
			})
		}
		go runDesktopHeartbeat(ctx, report)
		// No UI refreshes for over a minute, including one missed API report.
		for i := 0; i < 70; i++ {
			synctest.Wait()
			got, _ := agent.InspectDesktopUpdates("", time.Now())
			if got == nil || *got != want {
				t.Fatalf("stale report at %ds: %v", i, got)
			}
			time.Sleep(time.Second)
		}
		synctest.Wait()
		if attempts != 15 || inspections != 2 {
			t.Fatalf("attempts=%d disk inspections=%d", attempts, inspections)
		}
		cancel()
		synctest.Wait()
		time.Sleep(16 * time.Second)
		synctest.Wait()
		if got, _ := agent.InspectDesktopUpdates("", time.Now()); got != nil || attempts != 15 {
			t.Fatal("closed UI still reported", got, attempts)
		}
	})
}

func TestDesktopHeartbeatSharesRendererGate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var reporter updateReporter
		calls := 0
		send := func(attempt context.Context, _ bool) bool {
			calls++
			if calls == 1 {
				<-attempt.Done()
				return false
			}
			return true
		}
		reporter.submit(ctx, "CURRENT", send)
		synctest.Wait()
		reporter.submit(ctx, "DOWNLOADING", send)
		synctest.Wait()
		if calls != 1 {
			t.Fatal("overlapping reports")
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		reporter.submit(ctx, "CURRENT", send)
		synctest.Wait()
		if calls != 1 {
			t.Fatal("duplicate report during cooldown")
		}
		reporter.submit(ctx, "DOWNLOADING", send)
		synctest.Wait()
		if calls != 2 {
			t.Fatal("phase change was throttled")
		}
	})
}
