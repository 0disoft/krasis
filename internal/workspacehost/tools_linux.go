//go:build linux && desktop

package workspacehost

import (
	"context"
	"os"
	"os/exec"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/productpanel"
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
		return openLocalFolder(s.ctx, paths.Diagnostics)
	})
	s.diagnostics.ConfigureCollectionStorage(func() (*productlog.CollectionReceipt, error) { return productlog.LoadCollectionReceipt(s.base) }, func(r productlog.CollectionReceipt) error { return productlog.SaveCollectionReceipt(s.base, r) })
}
func (s *WorkspaceService) UpdateSettings(peer string) productpanel.UpdateSettingsSnapshot {
	return s.updates.Status(peer)
}

func openLocalFolder(ctx context.Context, path string) error {
	cmd := exec.CommandContext(ctx, "xdg-open", path)
	cmd.Stdout = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
