package netobserve

import (
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

func gatewayNeighbors() []gatewayNeighbor {
	routes, _ := os.ReadFile("/proc/net/route")
	arp, _ := os.ReadFile("/proc/net/arp")
	return linuxGateways(string(routes), string(arp))
}

func linuxGateways(routes, arp string) []gatewayNeighbor {
	var gateways []gatewayNeighbor
	for _, line := range strings.Split(routes, "\n") {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(f[3], 16, 32)
		if err != nil || flags&3 != 3 {
			continue
		}
		raw, err := strconv.ParseUint(f[2], 16, 32)
		if err != nil {
			continue
		}
		var ip [4]byte
		binary.NativeEndian.PutUint32(ip[:], uint32(raw))
		g := gatewayNeighbor{name: f[0], ip: netip.AddrFrom4(ip)}
		for _, row := range strings.Split(arp, "\n") {
			a := strings.Fields(row)
			if len(a) < 6 || a[5] != g.name || a[0] != g.ip.String() {
				continue
			}
			state, err := strconv.ParseUint(a[2], 0, 32)
			if err == nil && state&2 != 0 {
				g.mac, _ = net.ParseMAC(a[3])
			}
		}
		gateways = append(gateways, g)
	}
	return gateways
}
