package lanbroadcast

import (
	"net"
	"testing"
)

func TestPrivateTarget(t *testing.T) {
	lan := &net.IPNet{IP: net.IPv4(172, 17, 42, 7), Mask: net.CIDRMask(20, 32)}
	if network, ip := PrivateTarget(lan); network != lan || !ip.Equal(net.IPv4(172, 17, 47, 255)) {
		t.Fatalf("wrong subnet or destination: %v %v", network, ip)
	}
	for _, address := range []net.Addr{
		&net.IPAddr{IP: lan.IP},
		&net.IPNet{IP: net.IPv4(203, 0, 113, 2), Mask: lan.Mask},
		&net.IPNet{IP: net.ParseIP("fd00::1"), Mask: net.CIDRMask(64, 128)},
		&net.IPNet{IP: lan.IP, Mask: net.CIDRMask(64, 128)},
	} {
		if network, ip := PrivateTarget(address); network != nil || ip != nil {
			t.Fatalf("unexpected broadcast for %v: %v %v", address, network, ip)
		}
	}
}
