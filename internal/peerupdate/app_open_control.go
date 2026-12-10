package peerupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"time"
)

func (m *Manager) runAppOpenControl(ctx context.Context, client *http.Client, address, peer string, authorized func() bool) {
	wake, unregister := m.watchPeerConnect(peer)
	defer unregister()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
			m.sendPeerConnect(ctx, client, address, peer, authorized)
		case <-tick.C:
			if !authorized() {
				continue
			}
			data, _ := json.Marshal(m.info(peer))
			attempt, cancel := context.WithTimeout(ctx, 6*time.Second)
			req, _ := http.NewRequestWithContext(attempt, http.MethodPost, "https://"+address+"/v2/status", bytes.NewReader(data))
			req.Header.Set("Content-Type", "application/json")
			ok := m.exchangeStatus(client, req, peer)
			cancel()
			if ok && authorized() {
				m.pollAppOpen(ctx, client, address, peer, authorized)
				m.pollPeerConnect(ctx, client, address, peer, authorized)
			}
		}
	}
}

func (m *Manager) watchPeerConnect(peer string) (<-chan struct{}, func()) {
	m.peerConnect.mu.Lock()
	defer m.peerConnect.mu.Unlock()
	if m.peerConnect.wake == nil {
		m.peerConnect.wake = make(map[string]chan struct{})
	}
	wake := make(chan struct{}, 1)
	m.peerConnect.wake[peer] = wake
	return wake, func() {
		m.peerConnect.mu.Lock()
		defer m.peerConnect.mu.Unlock()
		if m.peerConnect.wake[peer] == wake {
			delete(m.peerConnect.wake, peer)
		}
	}
}
