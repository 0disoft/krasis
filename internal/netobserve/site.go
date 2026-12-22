package netobserve

import (
	"crypto/sha256"
	"fmt"
	"net"
	"net/netip"
)

// PrivateSite identifies a single unambiguous local LAN. No raw hardware
// identifiers leave this package. A site is only a routing hint.
func PrivateSite() (string, netip.Prefix) {
	gateways := gatewayNeighbors()
	if len(gateways) != 1 {
		return "", netip.Prefix{}
	}
	g := gateways[0]
	nic, err := net.InterfaceByName(g.name)
	if err != nil || nic.Flags&net.FlagUp == 0 || nic.Flags&net.FlagLoopback != 0 {
		return "", netip.Prefix{}
	}
	addresses, err := nic.Addrs()
	if err != nil {
		return "", netip.Prefix{}
	}
	var prefix netip.Prefix
	for _, addr := range addresses {
		p, err := netip.ParsePrefix(addr.String())
		if err == nil && p.Addr().IsPrivate() && p.Contains(g.ip) && p.Bits() > 0 {
			if prefix.IsValid() {
				return "", netip.Prefix{}
			}
			prefix = p.Masked()
		}
	}
	return siteDigest(nic.HardwareAddr, g, prefix), prefix
}

type gatewayNeighbor struct {
	name string
	ip   netip.Addr
	mac  net.HardwareAddr
}

func siteDigest(adapter net.HardwareAddr, g gatewayNeighbor, p netip.Prefix) string {
	if !p.IsValid() || !g.ip.Is4() || !g.ip.IsPrivate() || !p.Contains(g.ip) {
		return ""
	}
	for _, mac := range []net.HardwareAddr{adapter, g.mac} {
		if len(mac) != 6 || mac[0]&1 != 0 || mac.String() == "00:00:00:00:00:00" {
			return ""
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%s/%s", adapter, p, g.ip, g.mac))))
}
