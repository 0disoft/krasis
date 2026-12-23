//go:build !windows && !linux

package residentagent

import "github.com/0disoft/krasis/internal/productlog"

func newHostSampler() (func() productlog.HostLoad, func()) {
	return func() productlog.HostLoad { return productlog.HostLoad{} }, func() {}
}
