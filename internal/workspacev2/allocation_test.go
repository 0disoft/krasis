package workspacev2

import (
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	"slices"
	"testing"
)

func TestIndependentAllocation(t *testing.T) {
	id := func(x string) string { return v1.SeedID("dual", x) }
	a := Allocation{Port: 45000, Groups: []Group{
		{ID: id("ab"), Source: id("a"), Target: id("b"), Generation: 3, Revision: 1},
		{ID: id("cd"), Source: id("c"), Target: id("d"), Generation: 9, Revision: 1},
	}}
	c := Command{Group: id("cd"), Expected: 8, Revision: 1, ID: id("run")}
	if !a.Matches(c, id("c"), id("d")) || a.Matches(c, id("d"), id("c")) {
		t.Fatal("pair scope")
	}
	for _, mutate := range []func(*Allocation){
		func(b *Allocation) { b.Groups[1].Source = id("b") },
		func(b *Allocation) { b.Groups[0].Source = id("d") },
		func(b *Allocation) { b.Groups[0].ID = id("cd") },
		func(b *Allocation) { b.Groups[1].Generation-- },
		func(b *Allocation) { b.Groups[0].Revision++ },
		func(b *Allocation) { b.Groups[1].Released = true },
		func(b *Allocation) { b.Groups = b.Groups[1:] },
		func(b *Allocation) {
			b.Groups = append(b.Groups, Group{ID: id("ef"), Source: id("e"), Target: id("f"), Generation: 4, Revision: 1})
		},
		func(b *Allocation) { b.Port = 65535 },
	} {
		b := a
		b.Groups = slices.Clone(a.Groups)
		mutate(&b)
		if b.Valid(c) || b.Digest() == a.Digest() {
			t.Fatal("invalid allocation", b)
		}
	}
}
