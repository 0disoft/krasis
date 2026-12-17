package filetransfer

import "testing"

func TestVerifiedProgress(t *testing.T) {
	var p Progress
	for i := int64(0); i < 5; i++ {
		if p.Advance("a", i, true) != (i >= 3) {
			t.Fatal(i)
		}
	}
	if p.Advance("a", 4, true) || p.Advance("a", 5, true) || p.Advance("a", 6, true) || p.Advance("a", 7, false) || p.Advance("a", 8, true) || p.Advance("a", 9, true) || p.Advance("b", 10, true) {
		t.Fatal("stale eligibility")
	}
}
