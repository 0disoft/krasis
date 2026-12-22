package netobserve

import (
	"net"
	"net/netip"
	"testing"
)

func TestPrivateSiteSameSubnet(t *testing.T) {
	routes := "wlan0 00000000 0101A8C0 0003 0 0 10 00000000"
	arp := "192.168.1.1 0x1 0x2 02:00:00:00:00:01 * wlan0"
	g := linuxGateways(routes, arp)
	if len(g) != 1 {
		t.Fatal(g)
	}
	p := netip.MustParsePrefix("192.168.1.0/24")
	adapter := net.HardwareAddr{2, 1, 2, 3, 4, 5}
	home := siteDigest(adapter, g[0], p)
	if home == "" {
		t.Fatal("missing site")
	}
	g[0].mac[5]++
	if home == siteDigest(adapter, g[0], p) {
		t.Fatal("same subnet collided")
	}
	if siteDigest(adapter, linuxGateways(routes, "")[0], p) != "" {
		t.Fatal("no neighbor")
	}
}
