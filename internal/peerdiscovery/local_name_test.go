package peerdiscovery

import (
	"net"
	"testing"
)

func TestRecoveryLocalCandidates(t *testing.T) {
	n := &net.IPNet{IP: net.ParseIP("192.168.68.2").To4(), Mask: net.CIDRMask(24, 32)}
	run := func(ips ...string) []string {
		var addrs []net.IP
		for _, x := range ips {
			addrs = append(addrs, net.ParseIP(x))
		}
		return localCandidates("192.168.68.54:45872", []*net.IPNet{n}, addrs)
	}
	if got := run("192.168.68.71", "192.168.68.71"); len(got) != 1 || got[0] != "192.168.68.71:45872" {
		t.Fatal(got)
	}
	if len(run("192.168.68.71", "192.168.68.72")) != 0 || len(run("192.168.69.1", "192.168.68.255", "192.168.68.2", "127.0.0.1", "8.8.8.8")) != 0 {
		t.Fatal("ambiguous or off-link hint")
	}
}
