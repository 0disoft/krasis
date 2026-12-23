package transport

import (
	"crypto/tls"
	"strings"
)

// Prefix only the selected layout's preferred protocol. A mixed pair
// negotiates its original protocol, including strict layout constraints.
const pressurePrefix = "krasis/1.flow/"

func EnableInputPressure(config *tls.Config) {
	if len(config.NextProtos) == 0 {
		return
	}
	preferred := config.NextProtos[0]
	if !validPeerProtocol(preferred) || strings.HasPrefix(preferred, pressurePrefix) {
		return
	}
	config.NextProtos = append([]string{pressurePrefix + preferred}, config.NextProtos...)
}

func (c *PeerConnection) SupportsInputPressure() bool {
	return c != nil && c.connection != nil && strings.HasPrefix(c.connection.ConnectionState().NegotiatedProtocol, pressurePrefix)
}

// The negotiated variant adds a single advisory bit. These helpers operate
// on owned frame buffers only. All other reserved bits remain invalid.
func MarkInputPressure(payload []byte) {
	if len(payload) >= heartbeatHeaderSize {
		payload[3] |= 1
	}
}
func TakeInputPressure(payload []byte) bool {
	if len(payload) < heartbeatHeaderSize || payload[3]&1 == 0 {
		return false
	}
	payload[3] &^= 1
	return true
}
