//go:build windows && desktop

package workspacehost

import (
	"runtime"

	"github.com/0disoft/krasis/internal/clipboardshelf"
	"github.com/0disoft/krasis/internal/launcherui"
)

func (s *WorkspaceService) writeShelfClipboard(draft clipboardshelf.Draft) string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s.clipGate.Lock()
	defer s.clipGate.Unlock()
	return shelfCode(launcherui.CopyShelfValue(s.clipboardWindow.Load(), draft.Text, draft.PNG))
}
