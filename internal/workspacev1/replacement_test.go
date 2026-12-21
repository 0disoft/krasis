package workspacev1

import (
	"strings"
	"testing"
)

func TestRotationDropsBothDirectionsInEverySpace(t *testing.T) {
	d := fixture()
	space := d.Spaces[a]
	space.Grants = append(space.Grants, Grant{Source: b, Target: c, Revision: 1, Text: true, Images: true, Files: true})
	d.Spaces[a] = space
	d.Spaces[c] = space
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	old := d.Devices[b].Key
	updated, err := d.Rotate(1, b, old, strings.Repeat("f", 64), true)
	if err != nil {
		t.Fatal(err)
	}
	for id, s := range updated.Spaces {
		if len(s.Grants) != 1 || s.Grants[0] != space.Grants[1] || len(d.Spaces[id].Grants) != 3 {
			t.Fatal("incorrect grant removal")
		}
	}
	if _, err := updated.Rotate(2, b, updated.Devices[b].Key, old, true); err == nil {
		t.Fatal("retired key accepted")
	}
}
