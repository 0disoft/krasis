package peerupdate

import (
	"context"
	"net/http"
)

func (m *Manager) runAppOpenControl(ctx context.Context, client *http.Client, address, peer string, authorized func() bool, ready <-chan struct{}) {
	wake, unregister := m.watchPeerConnect(peer)
	defer unregister()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
			m.sendPeerConnect(ctx, client, address, peer, authorized)
		case <-ready:
			if ctx.Err() == nil && authorized() {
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
