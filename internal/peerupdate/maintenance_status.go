package peerupdate

import "time"

func (m *Manager) maintenanceStatusInfo(peer string, response bool) PeerInfo {
	info := m.info(peer)
	if m.MaintenanceIdle == nil {
		return info
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state, exists := m.peers[peer]
	if !exists {
		return info
	}
	if response {
		state.challenge, state.challengeAt = randomID(), time.Now()
		info.MaintenanceChallenge = state.challenge
		m.peers[peer] = state
	} else {
		info.MaintenanceEcho = state.responseEcho
	}
	return info
}
