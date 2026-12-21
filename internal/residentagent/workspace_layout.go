package residentagent

import (
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// Rebuild authority from the local review and current pins on every run.
// Only the agreed routes and topology revision supersede the initial plan.
func activePairDocument(s appsettings.PairState, d v1.Document, r PairRun) (v1.Document, error) {
	if s.Stage == 0 || s.Retired && !r.Withdraw {
		if r.Layout != nil {
			return v1.Document{}, v1.ErrDenied
		}
		return d, nil
	}
	if s.Operation != r.Operation || s.Stage != r.Stage || s.CurrentPlan() != r.Review.Plan ||
		s.Document.Local != d.Local || s.Document.Active != d.Active || s.Pending != nil && r.Layout == nil {
		return v1.Document{}, v1.ErrStale
	}
	if s.Document.Revision > 1 {
		space := d.Spaces[d.Active]
		space.Routes = s.Document.Spaces[d.Active].Routes
		d.Spaces[d.Active] = space
		d.Revision = s.Document.Revision
	}
	digest, err := d.PairDigest()
	if err != nil || digest != s.Digest {
		return v1.Document{}, v1.ErrDenied
	}
	return d, nil
}

func agreeLayout(ch transport.WorkspaceChannel, first bool, j *appsettings.PairJournal, c appsettings.LayoutChange, plan string, validate func() error) error {
	state := j.State()
	decision, err := state.PreviewLayout(c)
	if err != nil {
		return err
	}
	// Both the previous and next shared digests, requested revision and
	// exact operation participate. An old peer cannot acknowledge this phase.
	replacement := c.Replacement != (v1.Replacement{})
	exchange := func(phase string) error {
		if replacement {
			phase = "replacement-" + phase
		}
		if err := validate(); err != nil {
			return err
		}
		msg := transport.PairDecision{Version: 1, Phase: phase, Operation: state.Operation, Digest: decision.Digest(), Floor: state.Floor}
		if _, err := ch.ExchangePair(msg, first); err != nil {
			return err
		}
		return validate()
	}
	if err = exchange("layout-review"); err != nil {
		return err
	}
	if replacement {
		err = j.PrepareReplacement(decision, plan)
	} else {
		err = j.PrepareLayout(decision)
	}
	if err != nil {
		return err
	}
	if err = exchange("layout-prepared"); err != nil {
		return err
	}
	if err = j.CommitLayout(decision); err != nil {
		return err
	}
	return exchange("layout-committed")
}

// Preview is read-only. Display confirmations describe the saved pair, not
// the physical monitor state of the other PC.
func (o *Operations) previewLayout(s appsettings.PairState, revision uint64, report v1.Report) v1.Report {
	layout, err := s.LayoutAt(revision)
	if err != nil || revision >= s.Document.Revision {
		report.Code = "stale"
		return report
	}
	latest, _, err := o.importProposal()
	if err != nil {
		return report
	}
	current := s.Document.Clone()
	for id, dev := range current.Devices {
		if id != current.Local && !latest.Workspace.Live(v1.SeedID("device", dev.Key)) {
			dev.Revoked = true
			current.Devices[id] = dev
		}
	}
	review := layout.Review(current)
	report.PreviewRevision = revision
	report.Outdated = latest.Digest() != s.CurrentPlan()
	report.UnavailableDevices = len(review.UnavailableDevices)
	report.UnconfirmedDisplays = len(review.UnconfirmedDisplays)
	report.Code = "review_required"
	if !report.Outdated && !s.Outstanding && s.Pending == nil && report.UnavailableDevices == 0 && report.UnconfirmedDisplays == 0 {
		if _, err = current.WithLayout(current.Revision, layout); err == nil {
			report.Code = "layout_checked"
		}
	}
	return report
}
