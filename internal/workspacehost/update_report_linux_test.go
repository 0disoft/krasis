//go:build linux && desktop

package workspacehost

import "testing"

func TestAPTPublishedAndInstalledAreIndependent(t *testing.T) {
	data := "krasis-workspace | 0.9.4~preview.g999-1 | https://other.invalid/ Packages\n" +
		"krasis-workspace | 0.9.4~preview.g623-2 | https://github.com/0disoft/krasis/releases/download/ubuntu-preview-apt/ ./ Packages"
	if got := aptChannelGeneration(data); got != 623 {
		t.Fatal(got)
	}
	id := "krasis-workspace;0.9.4~preview.g623-2;amd64;" + krasisAPTOrigin
	if !packageInstalled(id, "0.9.4~preview.g623-2") || packageInstalled(id, "0.9.4~preview.g623-1") || packageInstalled(id, "") {
		t.Fatal("incorrect installation proof")
	}
	for _, bad := range []string{"0.9.4~preview.g0623-1", "0.9.4~preview.g623-0", "0.9.4~preview.g623-1 extra"} {
		if packageGeneration(bad) != 0 {
			t.Fatal(bad)
		}
	}
}
