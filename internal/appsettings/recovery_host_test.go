package appsettings

import (
	"strings"
	"testing"
)

func TestRecoveryHost(t *testing.T) {
	root := t.TempDir()
	id := strings.Repeat("a", 64)
	for _, host := range []string{"name", "name.test", "-name.local", "a.b.local", "../foo.local", "foo.local:80"} {
		if _, err := SetRecoveryHost(root, id, host); err == nil {
			t.Fatal(host)
		}
	}
	for _, host := range []string{"Laptop-15.local", ""} {
		if _, err := SetRecoveryHost(root, id, host); err != nil {
			t.Fatal(err)
		}
		if got, err := RecoveryHost(root, id); err != nil || got != strings.ToLower(host) {
			t.Fatal(got, err)
		}
	}
}
