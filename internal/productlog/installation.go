package productlog

import (
	"errors"

	"github.com/0disoft/krasis/internal/installationdiag"
	"github.com/0disoft/krasis/internal/securefs"
)

const installationReceiptName = "installation-latest.json"

// SaveInstallation stores only a validated fixed-code/numeric receipt.
func SaveInstallation(base string, summary installationdiag.Summary) error {
	if !summary.Valid() {
		return errors.New("invalid installation receipt")
	}
	return saveDiagnosticReceipt(base, ".installation-", installationReceiptName, summary)
}

func readInstallationReceipt(dir *securefs.Directory) (*installationdiag.Summary, error) {
	return readDiagnosticReceipt(dir, installationReceiptName, 2048, installationdiag.Summary.Valid, "invalid installation receipt")
}
