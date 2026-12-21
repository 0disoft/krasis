package residentagent

import (
	"context"
	"errors"
	"os"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/truststore"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func stageReport(s appsettings.Stage) v1.Report {
	r := v1.Report{Schema: v1.MigrationSchema, Code: "empty"}
	if s.Proposal != nil {
		r = s.Proposal.Report()
		r.Code = "staged"
		r.Staged = true
	} else if s.Revision > 0 {
		r.Code = "rolled_back"
	}
	r.Revision, r.Operation = s.Revision, s.Request.Operation
	return r
}

func (o *Operations) Migration(ctx context.Context, r v1.Request) v1.Report {
	fail := v1.Report{Schema: v1.MigrationSchema, Code: "unavailable"}
	if !r.Valid() || o.localAppData == "" || ctx.Err() != nil {
		return fail
	}
	if r.Action == "pair-status" || r.Action == "layout-preview" {
		s, err := appsettings.ReadPairState(o.localAppData)
		switch {
		case errors.Is(err, os.ErrNotExist):
			fail.Code = "pair_none"
		case err != nil:
			return fail
		case s.Retired:
			fail.Code = "pair_retired"
		case s.Outstanding:
			fail.Code = "pair_release_pending"
		case s.Committed:
			fail.Code = "pair_committed"
		default:
			fail.Code = "pair_prepared"
		}
		if s.Committed && !s.Retired {
			if r.Action == "pair-status" {
				if s.ReviewedPlan != "" {
					fail.ReplacementState = "permissions_reviewed"
					if len(s.Document.Spaces[s.Document.Active].Grants) == 0 {
						fail.ReplacementState = "no_grants"
					}
				}
				if s.Pending != nil && s.Pending.Change.Replacement != (v1.Replacement{}) {
					fail.ReplacementState = "replacement_pending"
					if s.Pending.Change.Replacement.GrantOnly {
						fail.ReplacementState = "permissions_pending"
					}
				}
				if fail.ReplacementState != "" {
					fail.LocalKeyGeneration = s.Document.Devices[s.Document.Local].Generation
					fail.RemoteKeyGeneration = s.Document.Devices[s.Document.Other()].Generation
				}
			}
			fail.LayoutRevision = s.Document.Revision
			fail.LayoutPending = s.Pending != nil
			if len(s.History) > 0 {
				fail.OldestLayoutRevision = s.History[len(s.History)-1].Revision
			}
		}
		fail.Revision = s.Stage
		if r.Action == "layout-preview" {
			fail.Code = "unavailable"
			if err != nil || !s.Committed || s.Retired {
				return fail
			}
			return o.previewLayout(s, r.Expected, fail)
		}
		return fail
	}
	current, err := appsettings.ReadStage(o.localAppData)
	if err != nil {
		return fail
	}
	if r.Action == "status" && r.Operation != "" && r.Operation != current.Request.Operation {
		for _, prior := range current.History {
			if prior.Operation == r.Operation {
				return v1.Report{Schema: v1.MigrationSchema, Code: "previous_" + prior.Action, Revision: prior.Expected + 1, Operation: prior.Operation, Plan: prior.Plan}
			}
		}
		fail.Code = "unknown_operation"
		return fail
	}
	if r.Action == "status" || current.Request == r {
		return stageReport(current)
	}
	var proposal *v1.Proposal
	if r.Action != "rollback" {
		p, peers, err := o.importProposal()
		if err != nil || ctx.Err() != nil {
			return fail
		}
		report := p.Report()
		if r.Action == "check" {
			report.Comparison = o.compareLayout(ctx, p, peers)
			if ctx.Err() != nil {
				return fail
			}
		}
		report.Revision = current.Revision
		report.Staged = current.Proposal != nil
		report.Outdated = report.Staged && report.Plan != current.Request.Plan
		if p.Conflicts != 0 || p.Missing != 0 {
			report.Code = "review_required"
			return report
		}
		if r.Action == "check" {
			return report
		}
		proposal = &p
	}
	if ctx.Err() != nil {
		return fail
	}
	s, err := appsettings.CommitStage(o.localAppData, r, proposal)
	if errors.Is(err, v1.ErrStale) {
		fail.Code = "stale"
		return fail
	}
	if err != nil {
		return fail
	}
	return stageReport(s)
}

func (o *Operations) importProposal() (v1.Proposal, []truststore.MigrationPeer, error) {
	var p v1.Proposal
	store, ok := o.trust.(interface {
		MigrationSnapshot() (uint64, []truststore.MigrationPeer, error)
	})
	if !ok {
		return p, nil, v1.ErrInvalid
	}
	rev, peers, err := store.MigrationSnapshot()
	if err != nil {
		return p, nil, err
	}
	profiles, err := appsettings.LoadWorkspaceProfiles(o.localAppData)
	if err != nil {
		return p, nil, err
	}
	groups, err := appsettings.LoadDeviceGroups(o.localAppData)
	if err != nil {
		return p, nil, err
	}
	keys, err := appsettings.LoadInputShortcuts(o.localAppData)
	if err != nil {
		return p, nil, err
	}
	p, err = buildProposal(o.identity.Fingerprint, rev, peers, profiles, groups, keys)
	return p, peers, err
}

func buildProposal(self string, rev uint64, peers []truststore.MigrationPeer, profiles appsettings.WorkspaceProfiles, groups map[string]string, keys appsettings.InputShortcuts) (v1.Proposal, error) {
	local := v1.SeedID("device", self)
	screen := func(id string) string { return v1.SeedID("placeholder", id) }
	spaceID := func(mode appsettings.WorkspaceMode) string { return v1.SeedID("space", string(mode)) }
	d := v1.Document{Schema: v1.Schema, Revision: 1, SourceRevision: rev, Local: local, Active: spaceID(profiles.Active),
		Devices:  map[string]v1.Device{local: {Name: "Local", Generation: 1, Key: self}},
		Displays: map[string]v1.Display{screen(local): {Device: local}}, Spaces: map[string]v1.Space{}, Shortcuts: map[string]string{}}
	p := v1.Proposal{Review: map[string]bool{}, Hints: map[string]v1.Route{}}
	all := v1.Space{Name: "ALL", Members: map[string]string{local: ""}, Routes: map[string]v1.Route{}}
	lookup := map[string]string{}
	for _, record := range peers {
		key := record.Fingerprint
		id := v1.SeedID("device", key)
		dev := v1.Device{Name: record.Alias, Key: key, Generation: 1, Revoked: record.RevokedAt != nil, Group: groups[key]}
		d.Devices[id] = dev
		if dev.Revoked {
			continue
		}
		lookup[key] = id
		all.Members[id] = ""
		d.Displays[screen(id)] = v1.Display{Device: id}
		if record.AllowInboundControl {
			p.Review[id] = true
		}
		cp := record.Profile
		if cp == nil {
			continue
		}
		if cp.Fingerprint != key || cp.Validate() != nil {
			return p, v1.ErrInvalid
		}
		kind := "dial"
		if record.Role == transport.AuthenticatedPeerConnector {
			kind = "bind"
		} else if record.Role != transport.AuthenticatedPeerListener {
			return p, v1.ErrInvalid
		}
		dev.Endpoints = []v1.Endpoint{{Kind: kind, Address: cp.Address}}
		d.Devices[id] = dev
		edge := control.ScreenEdge(cp.Edge)
		if record.Vertical != "" {
			edge = control.ScreenEdge(record.Vertical)
		}
		band := record.Overlap
		if !band.Enabled() {
			band.Local = control.EdgeSpan{Start: 2, End: 98}
			band.Remote = band.Local
		}
		p.Hints[id] = v1.Route{From: v1.Port{Display: screen(local), Edge: edge, Span: band.Local}, To: v1.Port{Display: screen(id), Edge: edge.Opposite(), Span: band.Remote}, Rearm: cp.Rearm()}
	}
	resolve := func(key string) string {
		if key != "" && lookup[key] == "" {
			p.Missing++
		}
		return lookup[key]
	}
	for digit, key := range keys {
		if id := resolve(key); id != "" {
			d.Shortcuts[digit] = id
		}
	}
	d.Spaces[spaceID(appsettings.WorkspaceAll)] = all
	for mode, old := range profiles.Spaces {
		s := v1.Space{Name: old.Name, Members: map[string]string{local: ""}, Routes: map[string]v1.Route{}, Input: resolve(old.Targets.InputPeer), Files: resolve(old.Targets.FilePeer)}
		for key, label := range old.Members {
			if id := resolve(key); id != "" {
				s.Members[id] = label
			}
		}
		d.Spaces[spaceID(mode)] = s
	}
	// All is a directory, not an instruction to turn every saved connection
	// into an automatic route. An unselected peer remains a placement hint.
	for sid, s := range d.Spaces {
		if sid == spaceID(appsettings.WorkspaceAll) {
			continue
		}
		for id := range s.Members {
			if r, ok := p.Hints[id]; ok {
				for _, other := range s.Routes {
					if other.From.Edge == r.From.Edge && other.From.Span.Start <= r.From.Span.End && r.From.Span.Start <= other.From.Span.End {
						p.Conflicts++
					}
				}
				s.Routes[v1.SeedID("route", sid+id)] = r
			}
		}
	}
	p.Workspace = d
	if p.Conflicts == 0 {
		return p, d.Validate()
	}
	return p, nil
}
