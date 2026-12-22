package peerupdate

import "time"

const clipboardActivityTTL = 5 * time.Second

// RefreshFeatures only wakes existing owners. They recheck consent, trust,
// transfer deadlines and checkpoints before doing any work. In particular,
// do not reselect a clipboard peer or renew a session-only permission.
func (m *Manager) RefreshFeatures(peer string) {
	if peer == "" {
		return
	}
	if m.ClipboardAccessTarget().Peer == peer {
		m.clipboardChanged()
	}
	m.files.wakeQueue()
}

// FeatureReadiness is a local diagnostic. Never use it for authorization.
type FeatureReadiness struct {
	Local, Remote ClipboardAccess
	FileLink      string
	PeerInput     string
	LastSeen      time.Time
	Online        bool
}

func (m *Manager) InspectFeatures(peer string, since, now time.Time) FeatureReadiness {
	var result FeatureReadiness
	if peer == "" {
		return result
	}
	m.mu.Lock()
	remote := m.peers.workspace(peer, now)
	result.LastSeen, result.Online = remote.LastSeen, remote.Online
	fresh := remote.Online && !m.peers[peer].sampled.Before(since)
	if fresh {
		result.PeerInput = remote.State
	}
	m.mu.Unlock()
	m.clipboard.mu.Lock()
	if m.clipboard.peer == peer {
		result.Local = m.clipboard.observedAccessLocked(now)
		if result.Local == ClipboardReady && (!now.Before(m.clipboard.activeUntil) || m.clipboard.activeUntil.Add(-clipboardActivityTTL).Before(since)) {
			result.Local = ClipboardRecovering
		}
		if fresh {
			result.Remote = remote.Capabilities.ClipboardAccess
			if result.Remote == ClipboardReady && !remote.ClipboardReady {
				result.Remote = ClipboardRecovering
			}
		}
	}
	m.clipboard.mu.Unlock()
	f := &m.files
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, job := range []*fileJob{f.out, f.in[peer]} {
		if job == nil || job.Peer != peer || !job.resumable || (job.State != fileSending && !job.acceptedReceive()) {
			continue
		}
		switch {
		case !job.deadline.IsZero() && !now.Before(job.deadline):
			result.FileLink = "EXPIRED"
			return result
		case job.waitingForLink(now) || job.lastControl.Before(since):
			result.FileLink = fileWaitingLink
		case job.resuming && result.FileLink != fileWaitingLink:
			result.FileLink = fileResuming
		case result.FileLink == "":
			switch job.State {
			case fileSending:
				result.FileLink = "SENDING"
			case fileAccepted:
				result.FileLink = "ACCEPTED"
			case fileReading:
				result.FileLink = "RECEIVING"
			}
		}
	}
	return result
}
