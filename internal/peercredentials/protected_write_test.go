//go:build linux || windows

package peercredentials

import (
	"errors"
	"os"
	"testing"

	"github.com/0disoft/krasis/internal/securefs"
)

func TestProtectedTemporaryCleanupOnPromotionFailure(t *testing.T) {
	base := t.TempDir()
	dir, err := securefs.OpenDirectory(base)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	rejected := errors.New("promotion rejected")
	err = WriteProtectedTemporary(dir, ".test-", []byte("content"), func(name string) error {
		file, err := dir.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := ValidateSecurityFileHandle(file); err != nil {
			t.Fatal(err)
		}
		return rejected
	})
	if err != rejected {
		t.Fatalf("lost promotion error: %v", err)
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
		t.Fatalf("temporary file cleanup: %v, %v", entries, err)
	}
}
