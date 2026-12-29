package productlog

import (
	"errors"

	"github.com/0disoft/krasis/internal/installationdiag"
	"github.com/0disoft/krasis/internal/peercredentials"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/securefs"
)

const installationReceiptName = "installation-latest.json"

// SaveInstallation stores only a validated fixed-code/numeric receipt.
func SaveInstallation(base string, summary installationdiag.Summary) error {
	r := InstallationRecorder{Base: base}
	defer r.Close()
	return r.Save(summary)
}

// InstallationRecorder is owned by one synchronous installer invocation.
// Keep the directory handle, never a receipt file or a past permission check.
type InstallationRecorder struct {
	Base string
	dir  *securefs.Directory
}

func (r *InstallationRecorder) Close() {
	if r.dir != nil {
		r.dir.Close()
		r.dir = nil
	}
}

func (r *InstallationRecorder) Save(summary installationdiag.Summary) error {
	if !summary.Valid() {
		return errors.New("invalid installation receipt")
	}
	if r.dir == nil {
		dir, err := productidentity.PrepareDiagnostics(r.Base)
		if err != nil {
			return err
		}
		r.dir = dir
	}
	if err := peercredentials.ValidateSecurityDirectoryHandle(r.dir.Handle()); err != nil {
		r.Close()
		return err
	}
	err := writeDiagnosticReceipt(r.dir, ".installation-", installationReceiptName, summary)
	if err != nil {
		r.Close()
	}
	return err
}

func readInstallationReceipt(dir *securefs.Directory) (*installationdiag.Summary, error) {
	return readDiagnosticReceipt(dir, installationReceiptName, 2048, installationdiag.Summary.Valid, "invalid installation receipt")
}
