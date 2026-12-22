//go:build !windows && !linux

package netobserve

import "context"

func watchPath(context.Context, func()) {}
