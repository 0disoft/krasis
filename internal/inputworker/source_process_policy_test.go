package inputworker

import "testing"

func TestProcessPolicyRestoresOnlyOwnedPriority(t *testing.T) {
	const normal, raised = 1, 2
	for _, tc := range []struct {
		initial, external, final uint32
		writes                   int
	}{
		{0, 0, 0, 0}, {normal, 0, normal, 2}, {raised, 0, raised, 0}, {normal, 3, 3, 1},
	} {
		priority, writes := tc.initial, 0
		restore := scopedProcessPriority(normal, raised, func() uint32 { return priority }, func(p uint32) bool { priority = p; writes++; return true })
		if tc.initial == normal && priority != raised {
			t.Fatal("missing promotion")
		}
		if tc.external != 0 {
			priority = tc.external
		}
		restore()
		restore()
		if priority != tc.final || writes != tc.writes {
			t.Fatal(tc, priority, writes)
		}
	}
}
