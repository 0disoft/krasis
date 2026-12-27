package appsettings

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDeviceGroupsHaveSeparatePersistenceAndCanBeCleared(t *testing.T) {
	base := t.TempDir()
	left, right := strings.Repeat("a", 64), strings.Repeat("b", 64)
	resume := Resume{Alias: "Room", Fingerprint: left}
	if err := SaveResume(base, resume); err != nil {
		t.Fatal(err)
	}
	if _, err := SetDeviceGroup(base, left, " 기기 A "); err != nil {
		t.Fatal(err)
	}
	if _, err := SetDeviceGroup(base, right, "기기 B"); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadDeviceGroups(base); err != nil || !reflect.DeepEqual(got, map[string]string{left: "기기 A", right: "기기 B"}) {
		t.Fatal(got, err)
	}
	for _, invalid := range []string{strings.Repeat("가", 49), "b\u202ea"} {
		if _, err := SetDeviceGroup(base, right, invalid); !errors.Is(err, ErrInvalidDeviceGroup) {
			t.Fatal("invalid group changed storage", err)
		}
	}
	if _, err := SetDeviceGroup(base, left, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadDeviceGroups(base); err != nil || !reflect.DeepEqual(got, map[string]string{right: "기기 B"}) {
		t.Fatal(got, err)
	}
	if got, err := LoadResume(base); err != nil || got != resume {
		t.Fatal("group modification changed resume preferences", got, err)
	}
}

func TestDeviceGroupUnicodeBoundary(t *testing.T) {
	base := t.TempDir()
	peer := strings.Repeat("a", 64)
	label := strings.Repeat("😀", 48)
	if _, err := SetDeviceGroup(base, peer, " "+label); err != nil {
		t.Fatal(err)
	}
	if _, err := SetDeviceGroup(base, peer, label+"x"); !errors.Is(err, ErrInvalidDeviceGroup) {
		t.Fatal("expected oversized group to be rejected", err)
	}
	groups, err := LoadDeviceGroups(base)
	if err != nil || groups[peer] != label {
		t.Fatal("expected the complete 48-character label", groups, err)
	}
}
