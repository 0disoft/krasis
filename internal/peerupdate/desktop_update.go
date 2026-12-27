package peerupdate

import "time"

const UpdateEvidenceGeneration = 686

// Times are measured on the inspecting machine. Remote timestamps are never trusted.
type UpdateEvidence struct {
	LocalAt          int64 `json:"localAt"`
	PeerAt           int64 `json:"peerAt"`
	LocalReconnected bool  `json:"localReconnected"`
	PeerReconnected  bool  `json:"peerReconnected"`
}

const DesktopUpdateGeneration = 623

// DesktopUpdate is display-only. It never authorizes an install, input
// handoff, maintenance pause or transfer. Zero means no observed generation.
type DesktopUpdate struct {
	App       int    `json:"app"`
	Installed int    `json:"installed,omitempty"`
	Candidate int    `json:"candidate,omitempty"`
	Channel   string `json:"channel"`
	Phase     string `json:"phase"`
}

func (d DesktopUpdate) Valid() bool {
	if d.App < DesktopUpdateGeneration || d.App > 1000000 || d.Installed < 0 || d.Installed > 1000000 || d.Candidate < 0 || d.Candidate > 1000000 {
		return false
	}
	switch d.Channel {
	case "APT", "PREVIEW", "RELEASE", "MANUAL":
	default:
		return false
	}
	switch d.Phase {
	case "APPROVAL", "IDLE", "CURRENT", "AVAILABLE", "CHECKING", "DOWNLOADING", "READY", "INSTALLING", "RESTARTING", "WAITING_SAFE_APPLY", "WAITING_SAFE_RESTART", "VERIFYING_AGENT", "RECONNECTING", "RECONNECTED", "FAILED", "CANCELLED", "WAITING_DESKTOP", "WAITING_PERMISSION_LOCAL", "WAITING_PERMISSION_PEER", "PERMISSION_EXPIRED", "PERMISSION_EXPIRED_PEER", "AGENT_UNVERIFIED", "NO_SAVED_CONNECTION", "OUTCOME_UNKNOWN", "NOT_RESUMED":
		return true
	}
	return false
}

type desktopReport struct {
	peer  string
	value DesktopUpdate
	at    time.Time
}

func (r desktopReport) fresh(now time.Time) *DesktopUpdate {
	if age := now.Sub(r.at); age < 0 || age > 15*time.Second || !r.value.Valid() {
		return nil
	}
	v := r.value
	return &v
}
func (m *Manager) ReportDesktopUpdate(d DesktopUpdate, now time.Time) {
	m.ReportDesktopRecovery(d, "", now)
}
func (m *Manager) ReportDesktopRecovery(d DesktopUpdate, peer string, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d.Valid() {
		m.desktopUpdate = desktopReport{peer, d, now}
	}
}
func (m *Manager) InspectDesktopUpdates(peer string, now time.Time) (*DesktopUpdate, *DesktopUpdate) {
	_, local, remote, _ := m.InspectUpdateProgress(peer, now)
	return local, remote
}
func (m *Manager) InspectUpdateProgress(peer string, now time.Time) (PeerInspection, *DesktopUpdate, *DesktopUpdate, *UpdateEvidence) {
	m.mu.Lock()
	defer m.mu.Unlock()
	info := m.peers.inspect(peer, now)
	e := &UpdateEvidence{}
	local := m.desktopUpdate.fresh(now)
	if local != nil {
		e.LocalAt = m.desktopUpdate.at.UnixMilli()
		e.LocalReconnected = peer != "" && m.desktopUpdate.peer == peer
	}
	v := m.peers[peer]
	if age := now.Sub(v.at); age < 0 || age > 6*time.Second || v.info.Generation < DesktopUpdateGeneration || v.info.Desktop == nil || !v.info.Desktop.Valid() {
		return info, local, nil, e
	}
	remote := *v.info.Desktop
	e.PeerAt = v.at.UnixMilli()
	e.PeerReconnected = v.info.Generation >= UpdateEvidenceGeneration && v.info.UpdateReconnected
	return info, local, &remote, e
}
