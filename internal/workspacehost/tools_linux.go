//go:build linux && desktop

package workspacehost

import (
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/productpanel"
	"os"
	"os/exec"
)

func (s *WorkspaceService) setupLinuxTools() {
	s.updates = productpanel.NewUpdateSettingsBridge(s.ctx, func() (productpanel.UpdateSettingsClient, error) { return localapi.OpenClient(s.control) })
	s.diagnostics = productpanel.NewDiagnosticsBridge(s.ctx, func() (productpanel.DiagnosticClient, error) { return localapi.OpenClient(s.control) }, func() error { _, err := productlog.Export(s.base); return err }, func() (bool, bool, error) {
		r, err := productlog.LoadCollectionReceipt(s.base)
		if err != nil {
			return false, false, err
		}
		if r != nil {
			return r.LocalSaved, r.PeerSaved, nil
		}
		return false, false, nil
	}, func() error {
		d, err := productidentity.PrepareDiagnostics(s.base)
		if err != nil {
			return err
		}
		defer d.Close()
		paths, err := productidentity.ResolveWindowsPaths(s.base)
		if err != nil {
			return err
		}
		cmd := exec.CommandContext(s.ctx, "xdg-open", paths.Diagnostics)
		cmd.Stdout = os.Stderr
		if err = cmd.Start(); err == nil {
			go cmd.Wait()
		}
		return err
	})
	s.diagnostics.ConfigureCollectionStorage(func() (*productlog.CollectionReceipt, error) { return productlog.LoadCollectionReceipt(s.base) }, func(r productlog.CollectionReceipt) error { return productlog.SaveCollectionReceipt(s.base, r) })
}
func (s *WorkspaceService) UpdateSettings(peer string) productpanel.UpdateSettingsSnapshot {
	return s.updates.Status(peer)
}
