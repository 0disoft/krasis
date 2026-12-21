package residentagent

import (
	"context"
	"errors"
	"net"
	"slices"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// SelectionReview is obtained locally, not decoded from a coordinator.
type SelectionReview struct {
	Change   v1.Selection
	Approved string
}
type SelectionDial func(context.Context, string) (net.Conn, PairRun, error)

// Stop independent jobs before acquiring the exclusive membership vote.
func (o *Operations) withSelection(ctx context.Context, review SelectionReview, coordinator bool, fn func(context.Context, *appsettings.PairJournal, v1.Selection) error) (result error) {
	change := review.Change
	change.Before = change.Before.Clone()
	digest, err := change.Digest()
	if err != nil || digest != review.Approved {
		return v1.ErrDenied
	}
	if !coordinator {
		release, err := o.drainWorkspaceJobs(ctx)
		if err != nil {
			return err
		}
		defer release()
	}
	return o.withWorkspaceDecision(ctx, func(ctx context.Context, j *appsettings.PairJournal) error {
		if j.State().Retired {
			return v1.ErrDenied
		}
		return fn(ctx, j, change)
	})
}

func (o *Operations) withWorkspaceDecision(ctx context.Context, fn func(context.Context, *appsettings.PairJournal) error) (result error) {
	if o.localAppData == "" || o.credentials == nil {
		return v1.ErrDenied
	}
	o.mu.Lock()
	if len(o.workspaceJobs) != 0 || o.workspacePair || o.sessionDone != nil || o.inputSwitch != nil || o.sessionFaulted || o.updateApplying || o.desktopChanging || o.maintenancePaused || o.root.Err() != nil {
		o.mu.Unlock()
		return v1.ErrDenied
	}
	o.workspacePair = true
	o.mu.Unlock()
	defer func() { o.mu.Lock(); o.workspacePair = false; o.mu.Unlock() }()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(o.root, cancel)
	defer stop()
	j, err := appsettings.OpenPairJournal(o.localAppData)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, j.Close()) }()
	state := j.State()
	if state.Leader != nil || state.Pending != nil || state.Outstanding {
		return v1.ErrDenied
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return fn(ctx, j)
}

func (o *Operations) selectionLink(ctx context.Context, j *appsettings.PairJournal, c v1.Selection, raw net.Conn, p PairRun, local, other string) (*pairLink, error) {
	if raw == nil || !v1.ValidHex(p.Operation, 32) || p.Stage == 0 {
		return nil, v1.ErrInvalid
	}
	s := j.State()
	if s.Stage != 0 && (p.Stage != s.Stage || p.Operation != s.Operation || p.Review.Plan != s.CurrentPlan()) {
		return nil, v1.ErrStale
	}
	r := PairRun{selection: true, Sending: true, Review: p.Review, Stage: p.Stage, Operation: p.Operation}
	l, err := o.preparePair(ctx, raw, r, j)
	if err != nil {
		return nil, err
	}
	d := l.doc
	if d.Local != local || d.Other() != other || d.Devices[local].Key != c.Before.Devices[local].Key || l.Peer.CertificateSHA256 != c.Before.Devices[other].Key {
		return nil, v1.ErrDenied
	}
	for _, key := range []string{c.Before.Active, c.Target} {
		space := c.Before.Spaces[key]
		if _, ok := space.Members[local]; !ok {
			continue
		}
		if _, ok := space.Members[other]; !ok {
			continue
		}
		view := c.Before
		view.Active = key
		if _, err = view.Project(d); err != nil {
			return nil, err
		}
	}
	return l, l.check()
}

func selectionMessage(review SelectionReview, member, phase string) transport.PairDecision {
	return transport.PairDecision{Version: 1, Phase: phase, Digest: review.Approved, Source: member, Operation: review.Change.Before.Local, Floor: review.Change.Before.Revision + 1}
}

// AcceptSelection serves one fresh pinned request. A participant prepared
// before a restart remains blocked until the original coordinator replies.
func (o *Operations) AcceptSelection(ctx context.Context, raw net.Conn, p PairRun, review SelectionReview) error {
	if raw == nil {
		return v1.ErrInvalid
	}
	defer raw.Close()
	return o.withSelection(ctx, review, false, func(ctx context.Context, j *appsettings.PairJournal, c v1.Selection) error {
		stop := context.AfterFunc(ctx, func() { raw.Close() })
		defer stop()
		leader := c.Before.Local
		self := c.Before.Displays[p.Review.LocalDisplay].Device
		if self == leader || !slices.Contains(c.Members(), self) {
			return v1.ErrDenied
		}
		l, err := o.selectionLink(ctx, j, c, raw, p, self, leader)
		if err != nil {
			return err
		}
		return l.AcceptSelection(selectionMessage(review, self, ""), func(phase string) error {
			if err := l.check(); err != nil {
				return err
			}
			state := j.State()
			if phase == "space-commit" {
				if state.Selection == nil {
					return v1.ErrStale
				}
				return j.SetSelection(review.Approved, appsettings.SelectionApplied)
			}
			if err := j.Prepare(p.Operation, p.Review.Plan, p.Stage, l.doc); err != nil {
				return err
			}
			if err := j.PrepareSelection(c); err != nil {
				return err
			}
			if phase == "space-abort" {
				return j.SetSelection(review.Approved, appsettings.SelectionCancelled)
			}
			if j.State().Selection.Phase != appsettings.SelectionPrepared {
				return v1.ErrStale
			}
			return nil
		})
	})
}

// SelectWorkspace persists one irreversible decision before broadcasting
// it. Repeating the same review replays that decision, never a fresh vote.
func (o *Operations) SelectWorkspace(ctx context.Context, review SelectionReview, dial SelectionDial, abort bool) error {
	if dial == nil {
		return v1.ErrInvalid
	}
	hash, err := review.Change.Digest()
	if err != nil || hash != review.Approved {
		return v1.ErrDenied
	}
	// Gracefully drain an active local sender. Other active work must
	// finish or be explicitly cancelled before this transaction can vote.
	o.mu.Lock()
	drain := o.workspaceDrain
	if drain != nil || len(o.workspaceJobs) > 0 {
		// Check retries before disturbing the current session. Revalidate
		// the same sender under the mutex after reading its durable receipt.
		o.mu.Unlock()
		state, e := appsettings.ReadPairState(o.localAppData)
		if e != nil {
			return e
		}
		if state.Document.Local != review.Change.Before.Local {
			return v1.ErrDenied
		}
		if record := state.Selection; record != nil {
			if record.Digest == hash {
				if abort && record.Phase == appsettings.SelectionCancelled || !abort && record.Phase == appsettings.SelectionApplied {
					return nil
				}
				return v1.ErrDenied
			}
			if review.Change.Attempt <= record.Change.Attempt {
				return v1.ErrStale
			}
		}
	} else {
		o.mu.Unlock()
	}
	release, err := o.drainWorkspaceJobs(ctx)
	if err != nil {
		return err
	}
	defer release()
	if drain != nil {
		o.mu.Lock()
		if o.workspaceDrain != drain {
			o.mu.Unlock()
			return v1.ErrStale
		}
		done := o.sessionDone
		close(o.workspaceDrain)
		o.workspaceDrain = nil
		o.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return o.withSelection(ctx, review, true, func(ctx context.Context, j *appsettings.PairJournal, c v1.Selection) error {
		d := c.Before
		state := j.State()
		if state.Document.Local != d.Local || !state.Committed {
			return v1.ErrDenied
		}
		if err := j.PrepareSelection(c); err != nil {
			return err
		}
		phase := j.State().Selection.Phase
		if phase == appsettings.SelectionApplied || phase == appsettings.SelectionCancelled {
			if abort != (phase == appsettings.SelectionCancelled) {
				return v1.ErrDenied
			}
			return nil
		}
		if abort && phase == appsettings.SelectionCommit || !abort && phase == appsettings.SelectionAbort {
			return v1.ErrDenied
		}
		members := c.Members()
		exchange := func(id, action string) error {
			bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			raw, p, err := dial(bounded, id)
			if raw != nil {
				defer raw.Close()
			}
			if err != nil {
				return err
			}
			if raw == nil {
				return v1.ErrDenied
			}
			stop := context.AfterFunc(bounded, func() { raw.Close() })
			defer stop()
			l, err := o.selectionLink(bounded, j, c, raw, p, d.Local, id)
			if err != nil {
				return err
			}
			_, err = l.ExchangePair(selectionMessage(review, id, action), true)
			return err
		}
		if phase == appsettings.SelectionPrepared {
			phase = appsettings.SelectionAbort
			if !abort {
				votes := map[string]uint64{d.Local: d.Revision + 1}
				for _, id := range members {
					if id == d.Local {
						continue
					}
					if err := exchange(id, "space-prepare"); err != nil {
						return err
					}
					votes[id] = d.Revision + 1
				}
				next, err := d.Select(d.Revision, c.Target, votes)
				if err != nil {
					return err
				}
				owner, err := v1.NewCoordinator(d, state.Floor)
				if err != nil {
					return err
				}
				if err = owner.Apply(next, true); err != nil {
					return err
				}
				phase = appsettings.SelectionCommit
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := j.SetSelection(review.Approved, phase); err != nil {
				return err
			}
		}
		action, final := "space-commit", appsettings.SelectionApplied
		if phase == appsettings.SelectionAbort {
			action, final = "space-abort", appsettings.SelectionCancelled
		}
		for _, id := range members {
			if id == d.Local {
				continue
			}
			if err := exchange(id, action); err != nil {
				return err
			}
		}
		return j.SetSelection(review.Approved, final)
	})
}
