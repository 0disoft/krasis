package peerupdate

import "time"

// WorkspaceRuntime is an observation of the running agent. It carries no
// input grant and is independent of desktop and package generation numbers.
type WorkspaceRuntime struct {
	Mode string `json:"mode"`
	Ring string `json:"ring"`
}

func (r WorkspaceRuntime) Valid() bool {
	switch r.Mode {
	case "IDLE", "LEGACY", "V1", "TRANSITION":
	default:
		return false
	}
	switch r.Ring {
	case "OFF", "TEST", "OPT_IN", "VERIFIED":
		return true
	}
	return false
}

// InspectWorkspaceRuntime requires the capability and platform to come
// from the same fresh authenticated exchange.
func (m *Manager) InspectWorkspaceRuntime(peer string, now time.Time) (WorkspaceRuntime, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.peers.workspace(peer, now)
	if !v.Online || v.Platform == "" || m.peers.inspect(peer, now).State != "ONLINE" || !v.Capabilities.Workspace.Valid() {
		return WorkspaceRuntime{}, ""
	}
	return v.Capabilities.Workspace, v.Platform
}
