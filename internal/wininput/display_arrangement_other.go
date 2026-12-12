//go:build !windows

package wininput

import "github.com/0disoft/krasis/internal/control"

func PreviewDisplayGeometry(control.ScreenEdge) DisplayGeometry { return DisplayGeometry{} }
func MonitorGeometry(control.ScreenEdge, control.ScreenEdge) DisplayGeometry {
	return DisplayGeometry{}
}
