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
	samples      [2]chunkSample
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

// Use verified progress rather than counting retransmissions as throughput.
// A stalled direction backs off both lanes until progress resumes.
type chunkSample struct {
	id     string
	offset int64
	at     time.Time
}

func (p *filePacing) track(idle bool, rtt time.Duration, now time.Time, local, remote *fileReceipt) {
	p.congested = false
	p.active = !idle
	p.slow = rtt > 150*time.Millisecond
	for i, r := range []*fileReceipt{local, remote} {
		s := &p.samples[i]
		if r == nil || r.Offset == nil {
			*s = chunkSample{}
			continue
		}
		// A backward acknowledgement can follow a checkpoint rollback.
		// Withdraw acceleration on both lanes before scheduling more chunks.
		if s.id == r.ID && (*r.Offset < s.offset || now.Before(s.at)) {
			p.slow = true
			*s = chunkSample{r.ID, *r.Offset, now}
			continue
		}
		// A verified advance below 256 KiB/s withdraws the extra boost.
		// Ignore short samples and never reward retries or a changed job.
		if dt := now.Sub(s.at); s.id == r.ID && *r.Offset > s.offset && dt >= 250*time.Millisecond && float64(*r.Offset-s.offset)/dt.Seconds() < 256*1024 {
			p.congested = true
		}
		if s.id != r.ID || *r.Offset != s.offset {
			*s = chunkSample{r.ID, *r.Offset, now}
		} else if now.Sub(s.at) >= time.Second {
			p.slow = true
		}
	}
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
