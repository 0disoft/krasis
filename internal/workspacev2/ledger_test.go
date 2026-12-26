package workspacev2

import (
	"encoding/json"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	"testing"
)

func TestRecoverExchange(t *testing.T) {
	id := func(s string) string { return v1.SeedID("test", s) }
	before := []Group{{id("a"), id("1"), id("2"), 3, 1, false}, {id("b"), id("3"), id("4"), 4, 1, false}}
	after := []Group{{id("a"), id("1"), id("4"), 5, 1, false}, {id("b"), id("3"), id("2"), 5, 1, false}}
	l := Ledger{before, &Exchange{id("op"), "prepared", before, after}}
	bad := l.Clone()
	bad.Swap.After[1].Target = id("4")
	if bad.Valid(5, 1) || !l.Valid(5, 1) {
		t.Fatal("device overlap")
	}
	if _, err := l.advance(id("op"), "released", 5, 1, false); err == nil {
		t.Fatal("release unknown")
	}
	for _, phase := range []string{"released", "committed", "committed"} {
		data, e := json.Marshal(l)
		if e != nil {
			t.Fatal(e)
		}
		var restored Ledger
		if e = json.Unmarshal(data, &restored); e != nil {
			t.Fatal(e)
		}
		if _, e = restored.advance(id("other"), phase, 5, 1, true); e == nil {
			t.Fatal("wrong operation")
		}
		votes := map[string]Vote{}
		for _, g := range before {
			for _, d := range []string{g.Source, g.Target} {
				votes[d] = Vote{l.Swap.Digest(), phase, true}
			}
		}
		incomplete := votes[id("4")]
		incomplete.Released = false
		votes[id("4")] = incomplete
		if _, e = restored.Recover(id("op"), phase, 5, 1, votes); e == nil {
			t.Fatal("unconfirmed release")
		}
		incomplete.Released = true
		votes[id("4")] = incomplete
		l, e = restored.Recover(id("op"), phase, 5, 1, votes)
		if e != nil || !l.Valid(5, 1) {
			t.Fatal(e)
		}
	}
	if _, err := l.advance(id("op"), "aborted", 5, 1, true); err == nil {
		t.Fatal("reversed commit")
	}
}
