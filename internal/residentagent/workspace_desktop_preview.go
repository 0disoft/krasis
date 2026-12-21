//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"time"

	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func (o *Operations) configureWorkspaceData() { o.updates.WorkspaceDataScope = o.desktopDataScope }

func (o *Operations) desktopCutoverBlock(r v1.PairReview) string {
	if o.updates == nil {
		return ""
	}
	if r.Send.Files != r.Receive.Files {
		return "file_grant_mismatch"
	}
	if !o.updates.WorkspaceDataIdle() {
		return "files_pending"
	}
	peer, _, _, _, scope := o.updates.DesktopClipboardPolicy(time.Now())
	if peer != "" && (peer != r.Peer || !r.Send.Text || !r.Receive.Text ||
		(scope == "" || scope == "images") && (!r.Send.Images || !r.Receive.Images) ||
		scope == "" && !r.Send.Files) {
		return "clipboard_mismatch"
	}
	return ""
}
