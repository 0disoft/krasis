package wininput

import (
	"slices"
	"testing"
)

func TestSourceInputPriorityHintPreservesExplicitPolicyAndNativeFailure(t *testing.T) {
	for _, current := range []int32{-15, -2, -1, 0, 1, 2, 15, sourceInputPriorityUnknown} {
		for _, succeeds := range []bool{false, true} {
			calls := 0
			applied := promoteSourceInputThread(func() int32 { return current }, func(p int32) bool {
				calls++
				if p != sourceInputPriorityAboveNormal {
					t.Fatal("unbounded input priority", p)
				}
				return succeeds
			})
			want := 0
			if current == sourceInputPriorityNormal {
				want = 1
			}
			if calls != want || applied != (want == 1 && succeeds) {
				t.Fatal(current, succeeds, calls, applied)
			}
		}
	}
}

func TestSourceIPCReaderRestorePolicyAndFailure(t *testing.T) {
	for _, before := range []int32{-15, -2, -1, 0, 1, 2, 15, sourceInputPriorityUnknown} {
		for _, raiseOK := range []bool{false, true} {
			for _, restoreOK := range []bool{false, true} {
				var calls []int32
				restore := sourceInputThreadPriorityScope(func() int32 { return before }, func(p int32) bool {
					calls = append(calls, p)
					if len(calls) == 1 {
						return raiseOK
					}
					return restoreOK
				})
				canUnlock := restore()
				var want []int32
				if before == sourceInputPriorityNormal {
					want = append(want, sourceInputPriorityAboveNormal)
					if raiseOK {
						want = append(want, before)
					}
				}
				if !slices.Equal(calls, want) || canUnlock != (before != sourceInputPriorityNormal || !raiseOK || restoreOK) {
					t.Fatal(before, raiseOK, restoreOK, calls, canUnlock)
				}
			}
		}
	}
}
