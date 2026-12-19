package filetransfer

import (
	"testing"
	"time"
)

func TestQueueIntent(t *testing.T) {
	pending := func(id string) int {
		if id == "pending" {
			return 2
		}
		return -1
	}
	for _, tc := range []struct {
		action, id string
		ready      bool
		want       Edit
		code       string
	}{
		{"QUEUE_PAUSE", "q", true, Edit{-1, true}, "ok"},
		{"QUEUE_RESUME", "q", true, Edit{-1, false}, "ok"},
		{"QUEUE_PAUSE", "old", true, Edit{}, "stale_offer"},
		{"QUEUE_RESUME", "q", false, Edit{}, "stale_offer"},
		{"QUEUE_REMOVE", "active", true, Edit{}, "stale_offer"},
		{"QUEUE_REMOVE", "pending", true, Edit{2, false}, "ok"},
		{"SEND", "pending", true, Edit{}, "invalid_request"},
	} {
		if plan, code := PlanEdit(tc.action, tc.id, "q", tc.ready, pending); plan != tc.want || code != tc.code {
			t.Fatal(tc, plan, code)
		}
	}
}

func TestRecoveryRequiresQuietPeriod(t *testing.T) {
	var r Recovery
	now := time.Now()
	r.Observe(now, true)
	r.Observe(now.Add(time.Second), false)
	if r.Ready(now.Add(2 * time.Second)) {
		t.Fatal("boosted too early")
	}
	r.Observe(now.Add(2*time.Second), true)
	if r.Ready(now.Add(4*time.Second)) || !r.Ready(now.Add(5*time.Second)) {
		t.Fatal("quiet interval")
	}
}
