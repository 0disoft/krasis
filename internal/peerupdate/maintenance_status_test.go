package peerupdate

import (
	"testing"
	"time"
)

func TestMaintenanceIdleProofForBothManagementRoles(t *testing.T) {
	const peer = "paired-device"
	client := &Manager{MaintenanceIdle: func(string) bool { return true }}
	server := &Manager{MaintenanceIdle: func(string) bool { return true }}
	firstRequest := client.maintenanceStatusInfo(peer, false)
	server.observePeerExchange(peer, firstRequest, time.Time{}, true)
	if server.PeerMaintenanceIdle(peer, time.Now()) {
		t.Fatal("an unsolicited idle report became evidence")
	}
	response := server.maintenanceStatusInfo(peer, true)
	if response.MaintenanceChallenge == "" {
		t.Fatal("listener issued no status challenge")
	}
	client.observePeerExchange(peer, response, time.Now(), false)
	if !client.PeerMaintenanceIdle(peer, time.Now()) {
		t.Fatal("connector rejected its prompt authenticated response")
	}
	next := client.maintenanceStatusInfo(peer, false)
	server.observePeerExchange(peer, next, time.Time{}, true)
	if !server.PeerMaintenanceIdle(peer, time.Now()) {
		t.Fatal("listener did not accept the matching challenge echo")
	}
	if client.PeerMaintenanceIdle("another-peer", time.Now()) || server.PeerMaintenanceIdle(peer, time.Now().Add(5*time.Second)) {
		t.Fatal("proof leaked to another peer or outlived its freshness budget")
	}
	busy := next
	busy.MaintenanceIdle = false
	server.observePeer(peer, busy)
	server.observePeerExchange(peer, next, time.Time{}, true)
	if server.PeerMaintenanceIdle(peer, time.Now()) {
		t.Fatal("replayed echo renewed invalidated idle evidence")
	}
	client.observePeer(peer, busy)
	client.observePeerExchange(peer, response, time.Now().Add(-time.Second), false)
	if client.PeerMaintenanceIdle(peer, time.Now()) {
		t.Fatal("slow response renewed invalidated idle evidence")
	}
	stale := server.maintenanceStatusInfo(peer, true)
	v := server.peers[peer]
	v.challengeAt = time.Now().Add(-4 * time.Second)
	server.peers[peer] = v
	next.MaintenanceEcho = stale.MaintenanceChallenge
	server.observePeerExchange(peer, next, time.Time{}, true)
	if server.PeerMaintenanceIdle(peer, time.Now()) {
		t.Fatal("late echo renewed invalidated idle evidence")
	}
}
