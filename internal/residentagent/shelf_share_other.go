//go:build !linux && !windows

package residentagent

import "context"

func (*Operations) shareShelfItem(context.Context, string, string) string { return "rejected" }
