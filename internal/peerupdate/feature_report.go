package peerupdate

import (
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
)

// Only one explicit invitation at a time. No hostname is persisted here.
func (m *Manager) OfferName(peer, host string, now time.Time) bool {
	name := appsettings.LocalName(host)
	if !validID(peer, 64) || name == "" {
		return false
	}
	m.suggestionMu.Lock()
	defer m.suggestionMu.Unlock()
	m.suggestionPeer, m.suggestionHost, m.suggestionUntil = peer, name, now.Add(2*time.Minute)
	return true
}
func (m *Manager) recoverySuggestion(peer string, now time.Time) string {
	m.suggestionMu.Lock()
	defer m.suggestionMu.Unlock()
	if m.suggestionPeer == peer && now.Before(m.suggestionUntil) {
		return m.suggestionHost
	}
	return ""
}

type FeatureReport struct {
	Schema string `json:"schema"`
	Files  string `json:"files"`
	Resume bool   `json:"resume"`
	Batch  bool   `json:"batch"`
	Pacing bool   `json:"pacing"`
	Large  bool   `json:"large"`
}

func (m *Manager) FeatureReport(peer string, now time.Time) FeatureReport {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := FeatureReport{Schema: "krasis.features/v1", Files: "unknown"}
	v := m.peers.workspace(peer, now)
	if !v.Online {
		return result
	}
	c := v.Capabilities
	c.limitFiles(m.generation)
	switch {
	case m.generation < FileTransferGeneration:
		result.Files = "local_update"
	case m.peers[peer].info.Generation > 0 && m.peers[peer].info.Generation < FileTransferGeneration:
		result.Files = "peer_update"
	case !c.DeviceFiles:
		result.Files = "not_advertised"
	default:
		result.Files = "supported"
	}
	result.Resume, result.Batch, result.Large, result.Pacing = c.DeviceFileResume, c.DeviceFileBatch, c.DeviceFileLarge, c.DeviceFilePacing
	return result
}
