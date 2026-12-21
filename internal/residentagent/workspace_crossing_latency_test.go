//go:build (linux || windows) && krasis_latency

package residentagent

import (
	"context"
	"slices"
	"testing"
	"time"
)

// Rotate which path goes first on every iteration. All three modes use
// the same selected roster and the same two physical-source directions.
func TestSelectedCrossingLatency(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	src, dst, _ := votedRoster(t, ctx, true)
	modes := [3]string{"cold", "tls", "codec"}
	var observations [3][2][]crossingSample
	for i := range 204 {
		for j := range modes {
			k := (i + j) % len(modes)
			samples := crossingRound(t, ctx, src, dst, modes[k], "idle")
			if i >= 4 {
				for direction, sample := range samples {
					observations[k][direction] = append(observations[k][direction], sample)
				}
			}
		}
	}
	for direction, label := range []string{"B-C", "C-B"} {
		for k, mode := range modes {
			samples := observations[k][direction]
			if len(samples) != 200 {
				t.Fatal("incomplete trial")
			}
			var boundary, commit []time.Duration
			for _, s := range samples {
				boundary = append(boundary, s.boundary)
				commit = append(commit, s.commit)
			}
			slices.Sort(boundary)
			slices.Sort(commit)
			t.Logf("loopback %s %s n=200 boundary_p95=%v boundary_p99=%v commit_p95=%v commit_p99=%v unselected=0", label, mode, boundary[189], boundary[197], commit[189], commit[197])
		}
	}
}
