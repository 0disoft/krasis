package peerupdate

import "time"

const (
	filePacingGeneration    = 604
	filePacingHeader        = "X-Krasis-File-Pacing"
	filePacingFast          = "fast"
	fileControlInterval     = 250 * time.Millisecond
	fileFastControlInterval = 125 * time.Millisecond
	fileHealthyRTT          = 40 * time.Millisecond
	fileHealthySamples      = 3
)

// Each connector owns its own samples. A slow or missing authenticated
// response withdraws acceleration immediately; three fresh replies earn it.
type filePacing struct {
	healthy int
}

func (p *filePacing) observe(ready bool, elapsed time.Duration) bool {
	if !ready || elapsed < 0 || elapsed > fileHealthyRTT {
		p.healthy = 0
		return false
	}
	p.healthy = min(p.healthy+1, fileHealthySamples)
	return p.healthy == fileHealthySamples
}

func (m *Manager) canAccelerateFiles(peer string) bool {
	return m.generation >= filePacingGeneration && m.FileInputIdle != nil &&
		m.InspectWorkspace(peer, time.Now()).Capabilities.DeviceFilePacing && m.FileInputIdle()
}
