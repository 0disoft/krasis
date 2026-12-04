//go:build linux

package workspacehost

import "testing"

func TestKrasisAPTCandidate(t *testing.T) {
	const next = "krasis-workspace;0.9.4~preview.g582-1;amd64;" + krasisAPTOrigin
	events := []packageEvent{
		{ID: "krasis-workspace;0.9.4~preview.g999-1;amd64;other-origin"},
		{ID: "krasis-workspace;0.9.4~preview.g999-1;arm64;" + krasisAPTOrigin},
		{ID: "krasis-workspace;0.9.4~preview.g581-1;amd64;" + krasisAPTOrigin},
		{ID: next},
	}
	id, generation, err := krasisAPTCandidate(events, 581)
	if err != nil || id != next || generation != 582 {
		t.Fatalf("candidate = %q, %d, %v", id, generation, err)
	}
	if _, _, err := krasisAPTCandidate(append(events, packageEvent{ID: "krasis-workspace;0.9.4~preview.g583-1;amd64;" + krasisAPTOrigin}), 581); err == nil {
		t.Fatal("ambiguous preview candidate accepted")
	}
	if id, _, err := krasisAPTCandidate(events, 582); err != nil || id != "" {
		t.Fatalf("unexpected update at g582: %q %v", id, err)
	}
}

func TestPackageKitSimulationAllowsOnlyOneProductUpgrade(t *testing.T) {
	const next = "krasis-workspace;0.9.4~preview.g582-1;amd64;" + krasisAPTOrigin
	expected := []packageEvent{{Info: pkUpdating, ID: next}}
	if !krasisOnlyUpgrade(expected, next) {
		t.Fatal("single product upgrade denied")
	}
	if krasisOnlyUpgrade(nil, next) {
		t.Fatal("no-op simulation accepted")
	}
	for _, info := range []uint32{pkUpdating, 12, 13, 14, 15, 19, 20} {
		if krasisOnlyUpgrade(append(expected, packageEvent{Info: info, ID: "unrelated"}), next) {
			t.Fatalf("second action %d accepted", info)
		}
	}
}
