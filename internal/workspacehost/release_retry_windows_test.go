//go:build windows && desktop

package workspacehost

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/releaseupdate"
)

func TestReleaseUpdaterChecksAtStartupAndHourlyWhenEnabled(t *testing.T) {
	// An unconfigured key lets the worker reach a terminal check state without a network request.
	key := releaseupdate.PublicKey
	releaseupdate.PublicKey = ""
	t.Cleanup(func() { releaseupdate.PublicKey = key })
	for _, test := range []struct {
		name    string
		enabled bool
		want    string
	}{
		{name: "enabled", enabled: true, want: "UNCONFIGURED"},
		{name: "disabled", want: "IDLE"},
	} {
		t.Run(test.name, func(t *testing.T) {
			base := t.TempDir()
			t.Setenv("LOCALAPPDATA", base)
			if err := appsettings.Save(base, appsettings.Settings{Schema: appsettings.Schema, AutoUpdate: test.enabled}); err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				s := &WorkspaceService{ctx: ctx}
				s.release.value.State = "IDLE"
				s.release.wake = make(chan struct{}, 1)
				s.jobs.Add(1)
				go s.runReleaseUpdater()
				synctest.Wait()
				if got := s.ReleaseStatus().State; got != test.want {
					t.Fatalf("startup state = %s, want %s", got, test.want)
				}
				for hour := 1; hour <= 2; hour++ {
					// Make the next check observable even though it returns the same result.
					s.setRelease("IDLE", 0)
					time.Sleep(time.Hour - time.Nanosecond)
					synctest.Wait()
					if got := s.ReleaseStatus().State; got != "IDLE" {
						t.Fatalf("before hour %d: state = %s, want IDLE", hour, got)
					}
					time.Sleep(time.Nanosecond)
					synctest.Wait()
					if got := s.ReleaseStatus().State; got != test.want {
						t.Fatalf("at hour %d: state = %s, want %s", hour, got, test.want)
					}
				}
			})
		})
	}
}

func TestReleaseRetryBudgetReturnsToNormalCadence(t *testing.T) {
	for i, want := range []time.Duration{time.Hour, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, time.Hour} {
		if releaseCheckDelay(i) != want {
			t.Fatal("unbounded or excessive release retry", i)
		}
	}
}
