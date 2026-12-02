package pindiscovery

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDiscoveryListsAnInvitationOnlyOnceAcrossAddresses(t *testing.T) {
	nonce := strings.Repeat("a", 32)
	first, second := strings.Repeat("b", 32), strings.Repeat("c", 32)
	replies := []struct {
		ip string
		id string
	}{
		{ip: "192.168.1.7", id: first},
		{ip: "192.168.2.7", id: first},
		{ip: "192.168.1.9", id: second},
	}
	got, err := readCandidates(context.Background(), nonce, func(buf []byte) (int, *net.UDPAddr, error) {
		if len(replies) == 0 {
			return 0, nil, os.ErrDeadlineExceeded
		}
		reply := replies[0]
		replies = replies[1:]
		data, err := json.Marshal(announcement{Nonce: nonce, ID: reply.id, Port: 45871})
		return copy(buf, data), &net.UDPAddr{IP: net.ParseIP(reply.ip)}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != (Candidate{Address: "192.168.1.7:45871", ID: first}) || got[1].ID != second {
		t.Fatalf("discovery candidates = %+v", got)
	}
}

func TestDiscoveryNeverTreatsRepliesAsAuthority(t *testing.T) {
	nonce := strings.Repeat("a", 32)
	value := announcement{nonce, strings.Repeat("b", 32), 45871}
	data, _ := json.Marshal(value)
	got, ok := decode(data, nonce, net.ParseIP("192.168.1.7"))
	if !ok || got.Address != "192.168.1.7:45871" {
		t.Fatal("valid hint rejected")
	}
	for _, test := range []struct{ nonce, ip string }{{"wrong", "192.168.1.7"}, {nonce, "8.8.8.8"}} {
		if _, ok := decode(data, test.nonce, net.ParseIP(test.ip)); ok {
			t.Fatal("unrelated discovery reply accepted")
		}
	}
	if _, ok := decode([]byte(strings.Repeat("x", 513)), nonce, net.ParseIP("192.168.1.7")); ok {
		t.Fatal("oversize reply accepted")
	}
}

func TestInvitationRespondsAndClosesSocket(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	closer, err := advertiseAt(ctx, strings.Repeat("b", 32), 45871, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	server := closer.(*net.UDPConn)
	client, err := net.DialUDP("udp4", nil, server.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	client.SetDeadline(time.Now().Add(time.Second))
	nonce := strings.Repeat("a", 32)
	if _, err = client.Write([]byte(prefix + nonce)); err != nil {
		t.Fatal(err)
	}
	var buf [512]byte
	n, err := client.Read(buf[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := decode(buf[:n], nonce, net.IPv4(127, 0, 0, 1)); !ok {
		t.Fatal("invalid invitation response")
	}
	cancel()
	closer.Close()
	if _, err := server.WriteToUDP([]byte("closed"), client.LocalAddr().(*net.UDPAddr)); err == nil {
		t.Fatal("invitation socket survived close")
	}
}

func TestPINBroadcastFailures(t *testing.T) {
	addr := &net.IPNet{IP: net.IPv4(192, 168, 1, 20), Mask: net.CIDRMask(24, 32)}
	fault := errors.New("network unavailable")
	for _, tc := range []struct {
		name       string
		interfaces []net.Addr
		fail       int
		wantError  bool
	}{
		{"no LAN", nil, 0, false},
		{"all sends failed", []net.Addr{addr, addr}, 2, true},
		{"one LAN succeeded", []net.Addr{addr, addr}, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := broadcastProbe(context.Background(), []byte("probe"), tc.interfaces, func(b []byte, _ *net.UDPAddr) (int, error) {
				calls++
				if calls <= tc.fail {
					return 0, fault
				}
				return len(b), nil
			})
			if (err != nil) != tc.wantError || tc.wantError && !errors.Is(err, fault) || calls != len(tc.interfaces) {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}
