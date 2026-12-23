package transport

import (
	"crypto/tls"
	"strings"
)

// Prefix only the selected layout's preferred protocol. A mixed pair
// negotiates its original protocol, including strict layout constraints.
const pressurePrefix = "krasis/1.flow/"

const checkPrefix = "krasis/1.check/"

func basePeerProtocol(s string) string {
	if layout, ok := strings.CutPrefix(s, checkPrefix); ok {
		return layout
	}
	return strings.TrimPrefix(s, pressurePrefix)
}

func (c *PeerConnection) SupportsLinkCheck() bool {
	return c != nil && c.connection != nil && strings.HasPrefix(c.connection.ConnectionState().NegotiatedProtocol, checkPrefix)
}

func EnableInputPressure(config *tls.Config) {
	if len(config.NextProtos) == 0 {
		return
	}
	preferred := config.NextProtos[0]
	if !validPeerProtocol(preferred) || basePeerProtocol(preferred) != preferred {
		return
	}
	config.NextProtos = append([]string{checkPrefix + preferred, pressurePrefix + preferred}, config.NextProtos...)
}

func (c *PeerConnection) SupportsInputPressure() bool {
	return c.SupportsLinkCheck() || c != nil && c.connection != nil && strings.HasPrefix(c.connection.ConnectionState().NegotiatedProtocol, pressurePrefix)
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
