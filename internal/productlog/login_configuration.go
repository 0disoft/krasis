package productlog

import (
	"errors"

	"github.com/0disoft/krasis/internal/logindiag"
	"github.com/0disoft/krasis/internal/securefs"
)

const loginConfigurationReceiptName = "login-configuration-latest.json"

// SaveLoginConfiguration stores only a validated fixed-code/numeric receipt.
func SaveLoginConfiguration(base string, summary logindiag.Summary) error {
	if !summary.Valid() {
		return errors.New("invalid login configuration receipt")
	}
	return saveDiagnosticReceipt(base, ".login-configuration-", loginConfigurationReceiptName, summary)
}

func readLoginConfigurationReceipt(dir *securefs.Directory) (*logindiag.Summary, error) {
	return readDiagnosticReceipt(dir, loginConfigurationReceiptName, 2048, logindiag.Summary.Valid, "invalid login configuration receipt")
}
