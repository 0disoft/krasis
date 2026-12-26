package residentagent

import (
	"github.com/0disoft/krasis/internal/application"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

// Published once, only after OS cleanup and durable local release.
type localMotionRelease struct {
	command   v2.Command
	end       v2.MotionRelease
	uncertain bool
}

func (m *localMotionRelease) record(n int, result application.InputDisposition) {
	if m.uncertain {
		return
	}
	if n <= 0 || result != application.InputDispositionApplied && result != application.InputDispositionRetiredDrained {
		m.uncertain = true
		return
	}
	applied := result == application.InputDispositionApplied
	runs := m.end.Received
	var last uint64
	if len(runs) > 0 {
		last = runs[len(runs)-1].End
	}
	if last > ^uint64(0)-uint64(n) {
		m.uncertain = true
		return
	}
	if len(runs) == 0 || runs[len(runs)-1].Applied != applied {
		if len(runs) >= v2.MaxMotionRuns {
			m.uncertain = true
			return
		}
		runs = append(runs, v2.MotionRun{Applied: applied})
	}
	runs[len(runs)-1].End = last + uint64(n)
	m.end.Received = runs
}
