package productlog

import (
	"errors"
	"os"
	"time"

	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
)

type CleanupSummary struct {
	Time    string `json:"time"`
	Code    string `json:"code"`
	Removed int    `json:"removed"`
}

func (v CleanupSummary) valid() bool {
	_, err := time.Parse(time.RFC3339Nano, v.Time)
	return err == nil && v.Removed >= 0 && v.Removed <= 1024 && (v.Code == "completed" || v.Code == "failed")
}

func SaveCleanup(base string, value CleanupSummary) error {
	if !value.valid() {
		return errors.New("invalid cleanup receipt")
	}
	return saveDiagnosticReceipt(base, ".cleanup-", "cleanup-latest.json", value)
}

// CleanupReceipt is read-only, including when diagnostics have never existed.
func CleanupReceipt(base string) (*CleanupSummary, error) {
	paths, err := productidentity.ResolveWindowsPaths(base)
	if err != nil {
		return nil, err
	}
	if _, err = os.Lstat(paths.Diagnostics); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if _, err = peercredentials.ValidateSecurityDirectory(paths.Diagnostics); err != nil {
		return nil, err
	}
	dir, err := securefs.OpenReadDirectory(paths.Diagnostics)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return readCleanupReceipt(dir)
}

func readCleanupReceipt(dir *securefs.Directory) (*CleanupSummary, error) {
	return readDiagnosticReceipt(dir, "cleanup-latest.json", 1024, CleanupSummary.valid, "invalid cleanup receipt")
}
