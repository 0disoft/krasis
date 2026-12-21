package residentagent

import (
	"errors"
	"os"

	"github.com/0disoft/krasis/internal/appsettings"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// Management addresses can change. Only a live member's pinned identity
// identifies a desktop destination. Focus and the input term are irrelevant.
func (o *Operations) desktopDataScope(peer, format string, sending bool) string {
	s, e := appsettings.ReadPairState(o.localAppData)
	if errors.Is(e, os.ErrNotExist) || e == nil && s.Retired {
		return "legacy"
	}
	if e != nil || !s.Committed || s.Leader != nil || s.Pending != nil || s.Split.Digest != "" {
		return ""
	}
	d := s.Document
	local := d.Local
	scope := s.Digest
	if s.Selection != nil {
		d, e = s.Selection.Current()
		if e != nil || d.Devices[local].Key != s.Document.Devices[local].Key {
			return ""
		}
		scope, e = d.HandoffDigest()
		if e != nil {
			return ""
		}
	}
	space := d.Spaces[d.Active]
	if _, ok := space.Members[local]; !ok || !d.Live(local) {
		return ""
	}
	for id := range space.Members {
		if id == local || !d.Live(id) || d.Devices[id].Key != peer {
			continue
		}
		out, in := d.Permissions(local, id), d.Permissions(id, local)
		if !sending {
			out, in = in, out
		}
		if desktopGrant(out, in, format) {
			return s.Operation + scope
		}
	}
	return ""
}

func desktopGrant(out, in v1.Permissions, format string) bool {
	switch format {
	case "", "text":
		return out.Text
	case "png", "dib":
		return out.Images
	case "files":
		return out.Files
	case "device-files":
		return out.Files && in.Files // control frames combine offers and receipts
	}
	return false
}
