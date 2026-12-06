//go:build !linux && !windows

package residentagent

import "context"

func (*desktopIdleEvidence) watch(context.Context) {}
