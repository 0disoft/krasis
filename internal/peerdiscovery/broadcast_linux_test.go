package peerdiscovery

import (
	"net"
	"testing"
)

func TestDirectedBroadcastRepliesFromSelectedListener(t *testing.T) {
	ip := net.IPv4(127, 0, 0, 1)
	a, err := advertiseAt(t.Context(), 45872, &net.UDPAddr{IP: ip})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := advertiseBroadcast(t.Context(), 45872, a.conn, &net.IPNet{IP: ip, Mask: net.CIDRMask(8, 32)})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	found, err := discoverAt(t.Context(), []*net.UDPAddr{b.conn.LocalAddr().(*net.UDPAddr)})
	if err != nil || len(found) != 1 || found[0] != "127.0.0.1:45872" {
		t.Fatalf("got %v, %v", found, err)
	}
}
