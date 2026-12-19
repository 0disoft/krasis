package peerupdate

import (
	"time"

	"github.com/0disoft/krasis/internal/peerupdate/filetransfer"
)

const (
	filePacingGeneration    = 604
	fileBoostHeader         = "X-Krasis-Verified-Pacing"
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
	congested    bool
	progress     filetransfer.Progress
	boosted      bool
	healthy      int
	active, slow bool
	samples      [2]filetransfer.ChunkProgress
	recovery     filetransfer.Recovery
}

func (p *filePacing) observe(ready bool, elapsed time.Duration) bool {
	if !ready || elapsed < 0 || elapsed > fileHealthyRTT {
		p.boosted = false
		p.progress = filetransfer.Progress{}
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

func (p *filePacing) track(idle bool, rtt time.Duration, now time.Time, local, remote *fileReceipt) {
	p.active, p.slow, p.congested = !idle, rtt > 150*time.Millisecond, false
	for i, r := range []*fileReceipt{local, remote} {
		if r == nil || r.Offset == nil {
			p.samples[i] = filetransfer.ChunkProgress{}
			continue
		}
		slow, congested := p.samples[i].Observe(r.ID, *r.Offset, now)
		p.slow = p.slow || slow
		p.congested = p.congested || congested
	}
	p.recovery.Observe(now, p.slow || p.congested)
}
func (p filePacing) interval(normal time.Duration) time.Duration {
	if p.slow {
		return time.Second
	}
	if p.active {
		return 500 * time.Millisecond
	}
	if p.boosted && normal == fileFastControlInterval {
		return normal / 2
	}
	return normal
}

// Decide both lanes from a single capability snapshot and sample time.
func (pacing *filePacing) decide(idle bool, elapsed time.Duration, now time.Time, large, boost bool, local, remote *fileReceipt) bool {
	if large {
		pacing.track(idle, elapsed, now, local, remote)
	} else {
		pacing.slow = false
	}
	fast := pacing.observe(idle && !pacing.slow && pacing.recovery.Ready(now), elapsed)
	// Only one direction may earn the high-throughput interval. Never
	// accelerate two flows from the progress of just one.
	id, offset := "", int64(0)
	if r := local; r != nil && r.Offset != nil && remote == nil {
		id, offset = "in:"+r.ID, *r.Offset
	}
	if r := remote; r != nil && r.Offset != nil && local == nil {
		id, offset = "out:"+r.ID, *r.Offset
	}
	pacing.boosted = pacing.progress.Advance(id, offset, fast && !pacing.congested && large && boost)

	return fast
}
