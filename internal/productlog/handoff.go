package productlog

import "github.com/0disoft/krasis/internal/handoff"

func init() { allowed["handoff_profile"] = true }

func (l *Logger) Handoff(s handoff.Summary) {
	if l != nil && s.Valid() {
		l.timings.Observe(s)
		l.enqueueRecord(record{Code: "handoff_profile", Handoff: &s})
	}
}

func (l *Logger) HandoffTimings() handoff.TimingReport {
	if l == nil {
		return handoff.TimingReport{}
	}
	return l.timings.Report()
}

func (l *Logger) HandoffStages() handoff.StageReport {
	if l == nil {
		return handoff.StageReport{}
	}
	return l.timings.Stages()
}

func (l *Logger) InputPressure() bool { return l != nil && l.timings.InputPressure() }
