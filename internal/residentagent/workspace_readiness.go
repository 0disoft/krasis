package residentagent

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
)

func savedDecision(s appsettings.PairState, active bool) string {
	switch {
	case s.Retired:
		return "retired"
	case s.Outstanding:
		if active {
			return "reserved"
		}
		return "release"
	case s.Modern() && s.Transition.Phase == "prepared":
		return "prepared"
	case s.Pending != nil:
		return "layout"
	case s.Selection != nil:
		if _, err := s.Selection.Current(); err != nil {
			return "selection"
		}
		if s.Selection.Phase == appsettings.SelectionCancelled {
			return "cancelled"
		}
		return "applied"
	case !s.Committed:
		return "prepared"
	default:
		return "committed"
	}
}

func (o *Operations) Readiness(ctx context.Context, peer string) localapi.WorkspaceReadiness {
	result := localapi.WorkspaceReadiness{Saved: "unknown", Link: "UNKNOWN"}
	if o.localAppData == "" || ctx.Err() != nil {
		return result
	}
	o.mu.Lock()
	if c := o.recoveryLoop; c != nil {
		result.Recovery = c.phase
		result.Missing = peer != "" && peer == c.missing
		result.Link = o.sessionState
		if c.phase != "active" && c.phase != "witness" {
			result.Link = "RECONNECTING"
		}
	}
	done, active, input, fp := o.sessionDone, o.workspacePair, o.workspaceInput, o.sessionFingerprint
	native := o.sessionOutcome != nil && o.sessionOutcome.nativeWorkspace
	var since time.Time
	var edge string
	if o.sessionOutcome != nil && (fp == peer || fp == "" && input.peer == peer) {
		since, edge = o.sessionOutcome.readySince, o.sessionOutcome.edge
	}
	o.mu.Unlock()
	s, e := appsettings.ReadPairState(o.localAppData)
	switch {
	case errors.Is(e, os.ErrNotExist) || e == nil && s.Retired:
		if stage, err := appsettings.ReadStage(o.localAppData); err == nil {
			switch {
			case stage.Proposal != nil && stage.Revision > s.Stage:
				result.Saved = "staged"
			case s.Retired:
				result.Saved = "retired"
			default:
				result.Saved = "none"
			}
		}
	case e == nil:
		if s.Modern() && peer != "" && s.Document.Devices[s.Document.Other()].Key == peer {
			g := o.groupStatus(s)
			result.Group = &localapi.GroupSummary{ID: g.ID, Phase: g.Phase, Floor: g.Floor, Revision: g.Revision}
		}
		result.Saved = savedDecision(s, active || native)
		result.Vote = s.Leader != nil
	}
	if peer == "" || result.Recovery != "" {
		return result
	}
	status, err := o.workspaceStatusForPeer(ctx, 6, peer)
	if err != nil || status.WorkspaceInput == nil {
		return result
	}
	_, ok := status.WorkspaceInput.Peers[peer]
	if !ok {
		return result
	}
	var features peerupdate.FeatureReadiness
	if o.updates != nil {
		features = o.updates.InspectFeatures(peer, since, time.Now())
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if fp == peer || fp == "" && input.peer == peer {
		var current time.Time
		if o.sessionOutcome != nil {
			current = o.sessionOutcome.readySince
		}
		if current != since {
			return result
		}
	}
	if fp != o.sessionFingerprint || input != o.workspaceInput || done != o.sessionDone || active != o.workspacePair || status.State != o.stateLocked() {
		return result
	}
	if !features.LastSeen.IsZero() {
		result.LastSeenMillis = features.LastSeen.UnixMilli()
	}
	result.Progress = o.progressLocked(peer)
	result.Online, result.PeerInput = features.Online, features.PeerInput
	// Experimental sessions do not publish legacy permission observations.
	if active {
		return result
	}
	result.ClipboardLocal, result.ClipboardPeer, result.FileLink = string(features.Local), string(features.Remote), features.FileLink
	selected := o.sessionFingerprint
	if selected == "" {
		selected = o.workspaceInput.peer
	}
	if selected == peer {
		result.Link = status.State
		if status.State == "CONNECTED" && input.prepared {
			result.Edge = edge
		}
		if o.workspaceInput.peer == peer {
			result.LocalInput = status.WorkspaceInput.State
		}
		if o.peerPermissionExpiredLocked(peer) {
			result.LocalInput = peerupdate.InputPermissionExpired
		}
	} else if status.State == "FAULTED" {
		result.Link = "FAULTED"
	} else {
		result.Link = "LOCAL"
	}
	return result
}

// Scope display evidence to the newly acquired transport, even when the
// supervisor reuses the same runner and the peer fingerprint is unchanged.
func (observer *sessionObserver) prepareFeatures(peer, edge string) {
	o := observer.operations
	o.mu.Lock()
	if !observer.currentLocked() || o.sessionOutcome == nil || !workspaceConnecting(o.stateLocked()) || o.workspaceInput.peer != peer {
		o.mu.Unlock()
		return
	}
	o.sessionOutcome.readySince = time.Now()
	o.sessionOutcome.edge = edge
	updates := o.updates
	o.mu.Unlock()
	if updates != nil {
		updates.RefreshFeatures(peer)
	}
}

func (o *Operations) groupStatus(s appsettings.PairState) *localapi.GroupStatus {
	g := &localapi.GroupStatus{EntryConfirmation: s.Modern() && s.Transition.Ledger.Swap == nil, ID: s.GroupID(), Schema: s.Schema, Phase: "idle", Floor: s.Floor, Revision: s.Document.Revision, Outstanding: s.Outstanding, Source: s.Document.Local, Target: s.Document.Other()}
	g.SkipPositions = g.EntryConfirmation
	g.MultipleGroups = g.EntryConfirmation
	g.Swap = s.Modern() && (s.Transition.Intent == "multi-group" || s.Transition.Intent == "swap")
	if st := o.positions.Load(); g.SkipPositions && st != nil && st.group == g.ID && st.revision == g.Revision {
		g.ObservedRuns, g.Replaceable, g.Replaced = st.observed.Load(), st.eligible.Load(), st.replaced.Load()
		g.BaselineP99Micros = st.baseline.Load() / 1000
		g.PositionP99Micros = st.current.Load() / 1000
		g.PositionFallback = st.fallback.Load()
	}
	if t := s.Transition; t != nil {
		g.Phase = t.Intent + "_" + t.Phase
		if x := t.Ledger.Swap; x != nil {
			if m, _, ok := x.Member(s.Document.Local, x.Phase == "committed"); ok {
				g.Source, g.Target = m.Source, m.Target
			}
		}
		for _, r := range t.Ledger.Groups {
			if r.ID != g.ID || t.Ledger.Swap != nil {
				continue
			}
			g.Source, g.Target = r.Source, r.Target
			if r.Released {
				g.Phase = "released"
			} else {
				g.Phase = "reserved"
			}
		}
	}
	return g
}
