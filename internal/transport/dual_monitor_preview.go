package transport

import (
	"crypto/tls"
	"errors"
	"slices"
)

// Only a connector with two active monitors offers the private marker. It is
// never selected as a wire protocol. Older single-display peers negotiate
// the same ALPN and normalized coordinates they already use.
func LimitDualMonitorPreview(config *tls.Config, listener bool) {
	const marker = "krasis/1.preview-dual-base"
	if !listener {
		config.NextProtos = append(slices.Clone(config.NextProtos), marker)
		return
	}
	next := config.GetConfigForClient
	config.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if slices.Contains(hello.SupportedProtos, marker) {
			return nil, errors.New("dual-monitor preview requires a single-monitor peer")
		}
		if next != nil {
			return next(hello)
		}
		return nil, nil
	}
}
