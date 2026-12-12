//go:build !linux

package residentagent

import "context"

func (*Operations) watchAPT(context.Context, string) {}
