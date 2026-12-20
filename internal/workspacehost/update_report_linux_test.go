//go:build linux

package workspacehost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

func TestAutomaticAPTUsesDedicatedIndex(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	source := write("preview.list", "deb [arch=amd64] https://github.com/0disoft/krasis/releases/download/ubuntu-preview-apt/ ./\n")
	data, err := os.ReadFile("../../assets/linux/update.conf")
	if err != nil {
		t.Fatal(err)
	}
	config := write("update.conf", strings.NewReplacer("/etc/apt/sources.list.d/krasis-preview.sources", source, "/var/cache/krasis-update/lists/", dir+"/").Replace(string(data))+"\nAPT::Architecture \"amd64\";\n")
	if got := automaticAPTGeneration(t.Context(), config); got != 0 {
		t.Fatalf("empty index reported g%d", got)
	}
	name := "github.com_0disoft_krasis_releases_download_ubuntu-preview-apt_._Packages"
	for _, g := range []string{"653", "654"} {
		write(name, "Package: krasis-workspace\nVersion: 0.9.4~preview.g"+g+"-1\nArchitecture: amd64\nDescription: Preview\n\n")
		if got := automaticAPTGeneration(t.Context(), config); got != packageGeneration("0.9.4~preview.g"+g+"-1") {
			t.Fatalf("private index g%s reported g%d", g, got)
		}
	}
	if got := automaticAPTGeneration(t.Context(), filepath.Join(dir, "missing.conf")); got != 0 {
		t.Fatalf("missing config reported g%d", got)
	}
}
