package peerdiscovery

import (
	"net"
	"reflect"
	"testing"
)

func TestManagementDiscoveryAdmitsOnlyRequestedPortAndSubnet(t *testing.T) {
	ad, err := advertiseManagementAt(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}, func() []string {
		return []string{"127.0.0.1:24811", "127.0.0.1:25911", "0.0.0.0:24811"}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ad.Close()
	targets := []*net.UDPAddr{ad.conn.LocalAddr().(*net.UDPAddr)}
	loopback := &net.IPNet{IP: net.IPv4(127, 0, 0, 0).To4(), Mask: net.CIDRMask(8, 32)}
	other := &net.IPNet{IP: net.IPv4(192, 168, 1, 0).To4(), Mask: net.CIDRMask(24, 32)}
	for _, test := range []struct {
		name     string
		networks []*net.IPNet
		want     []string
	}{
		{"on subnet", []*net.IPNet{other, loopback}, []string{"127.0.0.1:24811"}},
		{"outside subnet", []*net.IPNet{other}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := discoverWithPrefix(t.Context(), targets, managementPrefix+"24811:", test.networks)
			if err != nil || !reflect.DeepEqual(got, test.want) {
				t.Fatalf("candidates = %v, error = %v, want %v", got, err, test.want)
			}
		})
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
