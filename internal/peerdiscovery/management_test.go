package peerdiscovery

import (
	"net"
	"reflect"
	"testing"
)

func TestManagementDiscoveryRepliesOnlyForRequestedLivePort(t *testing.T) {
	ad, err := advertiseManagementAt(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}, func() []string {
		return []string{"127.0.0.1:24811", "127.0.0.1:25911", "0.0.0.0:24811"}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ad.Close()
	targets := []*net.UDPAddr{ad.conn.LocalAddr().(*net.UDPAddr)}
	got, err := discoverWithPrefix(t.Context(), targets, managementPrefix+"24811:")
	if err != nil || !reflect.DeepEqual(got, []string{"127.0.0.1:24811"}) {
		t.Fatal(got, err)
	}
}

func TestManagementReplyUsesOnlyTheListeningIPOnTheSendersSubnet(t *testing.T) {
	networks := []net.Addr{
		&net.IPNet{IP: net.ParseIP("192.168.1.8").To4(), Mask: net.CIDRMask(24, 32)},
		&net.IPNet{IP: net.ParseIP("192.168.2.8").To4(), Mask: net.CIDRMask(24, 32)},
	}
	for _, test := range []struct {
		endpoint, sender string
		accept           bool
	}{
		{"192.168.1.8:24811", "192.168.1.4", true},
		{"192.168.1.9:24811", "192.168.1.4", false},
		{"192.168.2.8:24811", "192.168.1.4", false},
		{"192.168.1.8:24812", "192.168.1.4", false},
		{"0.0.0.0:24811", "192.168.1.4", false},
		{"192.168.1.8:24811", "203.0.113.1", false},
	} {
		ip, port := managementReplyEndpoint(test.endpoint, "24811", net.ParseIP(test.sender), networks)
		if (ip != nil && port == 24811) != test.accept {
			t.Fatalf("%+v: reply = %s:%d", test, ip, port)
		}
	}
}
