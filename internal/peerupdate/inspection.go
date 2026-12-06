package peerupdate

import "time"

const (
	InputWaitingPermission = "WAITING_PERMISSION"
	InputPermissionExpired = "PERMISSION_EXPIRED"
	InputSendOnly          = "SEND_ONLY"
	InputSendReceive       = "SEND_RECEIVE"
)

// InspectInput has a shorter freshness window than version inspection because
// permission prompts and connected input can change on the next status poll.
func (m *Manager) InspectInput(peer string, now time.Time) (state, platform string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	observation, ok := m.peers[peer]
	age := now.Sub(observation.at)
	if !ok || age < 0 || age > 6*time.Second {
		return "", ""
	}
	switch observation.info.InputState {
	case InputWaitingPermission, InputSendOnly, InputSendReceive:
		state = observation.info.InputState
	case InputPermissionExpired:
		if observation.info.Platform == "linux" {
			state = InputPermissionExpired
		}
	}
	switch observation.info.Platform {
	case "windows", "linux":
		platform = observation.info.Platform
		if platform == "linux" && observation.info.UpdateChannel == "APT" {
			platform = "ubuntu"
		}
	}
	return state, platform
}

// PeerMaintenanceIdle is a short-lived hint from the authenticated status exchange.
func (m *Manager) PeerMaintenanceIdle(peer string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.peers[peer]
	age := now.Sub(v.idleAt)
	return ok && !v.idleAt.IsZero() && v.info.MaintenanceIdle && age >= 0 && age < 4*time.Second
}

// PeerInspection is a read-only observation of the authenticated management
// channel. An absent or expired observation is never evidence of being offline.
type PeerInspection struct {
	Peer          string `json:"peer"`
	State         string `json:"state"`
	Generation    int    `json:"generation"`
	Revision      string `json:"revision"`
	UpdateChannel string `json:"updateChannel,omitempty"`
	Allowed       bool   `json:"allowed"`
}

func (m *Manager) InspectPeer(peer string, now time.Time) PeerInspection {
	v := PeerInspection{Peer: peer, State: "UNKNOWN"}
	m.mu.Lock()
	defer m.mu.Unlock()
	observation, ok := m.peers[peer]
	if !ok || observation.at.IsZero() {
		return v
	}
	age := now.Sub(observation.at)
	if age < 0 || age > 15*time.Second {
		v.State = "STALE"
		return v
	}
	info := observation.info
	if info.Protocol != 2 || info.Generation < 21 || info.Generation > 1000000 || (info.Revision != "" && !validID(info.Revision, 40)) {
		return v
	}
	v.State = "ONLINE"
	v.Generation = info.Generation
	v.Revision = info.Revision
	v.Allowed = info.Allowed
	if info.UpdateChannel == "APT" {
		v.UpdateChannel = info.UpdateChannel
	}
	return v
}
