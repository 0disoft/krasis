//go:build (windows || linux) && desktop

package workspacehost

import (
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/wininput"
)

func (s *WorkspaceService) MonitorSlot(edge string) string {
	if !wininput.DualMonitorPreview || !s.live() {
		return "disabled"
	}
	slot, err := appsettings.MonitorSlot(s.base, control.ScreenEdge(edge))
	if err != nil {
		return "unavailable"
	}
	return string(slot)
}
func (s *WorkspaceService) SetMonitorSlot(edge, slot string) bool {
	return wininput.DualMonitorPreview && s.live() && appsettings.SetMonitorSlot(s.base, control.ScreenEdge(edge), control.ScreenEdge(slot)) == nil
}
