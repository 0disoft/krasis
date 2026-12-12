//go:build linux && desktop

package workspacehost

import (
	"strings"
	"testing"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
)

func TestFaultWatchBudgetSurvivesReplacementAndBriefConnections(t *testing.T) {
	var watch faultWatch
	peer := appsettings.Resume{Alias: "B", Fingerprint: strings.Repeat("a", 64)}
	now := time.Now()
	for i, instance := range []string{"first", "second", "third"} {
		if watch.next(now, peer, instance) != "auto_diagnose" || watch.progress.Load() != int32(i+1) {
			t.Fatal("missing diagnosis or progress", i)
		}
		if watch.next(now.Add(time.Second), peer, instance) != "" {
			t.Fatal("did not wait")
		}
		now = now.Add(6 * time.Second)
		if watch.next(now, peer, instance) != "auto_recover" {
			t.Fatal("missing recovery", i)
		}
	}
	if watch.next(now.Add(time.Minute), peer, "fourth") != "" || watch.progress.Load() != -1 {
		t.Fatal("unbounded recovery")
	}
	watch.reset()
	if watch.next(now, peer, "fourth") != "auto_diagnose" || watch.progress.Load() != 1 {
		t.Fatal("explicit action did not rearm recovery")
	}
}
