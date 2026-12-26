//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/netip"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/wininput"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// Cutover runs only in explicit rehearsal builds. Previewing a local
// decision opens no socket and writes no proposal or pair state.
func (o *Operations) Cutover(ctx context.Context, q localapi.CutoverRequest) localapi.CutoverResult {
	result := localapi.CutoverResult{Code: "blocked"}
	if !q.Valid() {
		return result
	}
	if q.ConfirmedSession() && wininput.IsWaylandSession() {
		return localapi.CutoverResult{Code: "unsupported"}
	}
	if q.Exchange() {
		return o.exchange(ctx, q)
	}
	if q.Intent == "group-status" || q.Intent == "capabilities" {
		state, e := appsettings.ReadPairState(o.localAppData)
		if e != nil || !state.Committed || state.Retired || state.Operation != q.Operation || state.Stage != q.Stage || state.Document.Revision != q.Revision || state.CurrentPlan() != q.Review.Plan || (state.Document.Devices[state.Document.Other()].Key != q.Review.Peer && !o.assignedPeer(state, q.Review.Peer)) {
			return result
		}
		return localapi.CutoverResult{Code: "group_status", Group: o.groupStatus(state)}
	}
	if !q.InputV4() && q.Group != nil && q.Intent != "upgrade" && q.Intent != "rollback" && !q.GroupSession() {
		return localapi.CutoverResult{Code: "unsupported"}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var finishAdmission func(bool)
	err := o.withWorkspaceDecision(ctx, func(ctx context.Context, j *appsettings.PairJournal) error {
		state := j.State()
		if state.InputV4() && !q.InputV4() {
			result.Code = "input_v4_required"
			return v1.ErrDenied
		}
		if q.Group != nil {
			intent := q.Intent
			if q.GroupSession() && !q.InputV4() {
				intent = "session"
			}
			if !j.CompletedChange(intent, *q.Group) {
				if e := state.CheckChange(intent, *q.Group); e != nil {
					return e
				}
			}
		} else if state.Modern() {
			return v1.ErrDenied
		}
		withdraw := q.Intent == "withdraw"
		if state.Selection != nil || state.Split.Digest != "" || state.ReviewedPlan != "" {
			return v1.ErrDenied
		}
		if state.Stage != 0 && (!state.Retired || withdraw) {
			if state.Stage != q.Stage || state.Operation != q.Operation || state.Plan != q.Review.Plan || q.Layout == nil && state.Document.Revision != q.Revision {
				return v1.ErrStale
			}
		} else if state.Retired && (state.Operation == q.Operation || state.Stage >= q.Stage) {
			return v1.ErrStale
		}
		if (q.Intent == "input" || q.GroupSession()) && !nativeCommitted(state, q) {
			return v1.ErrDenied
		}
		stage, e := appsettings.ReadStage(o.localAppData)
		if e != nil || stage.Proposal == nil || stage.Request.Plan != q.Review.Plan || stage.Revision != q.Stage {
			return v1.ErrStale
		}
		id := v1.SeedID("device", q.Review.Peer)
		d := stage.Proposal.Workspace.Devices[id]
		route, ok := stage.Proposal.Hints[id]
		if !ok || d.Revoked || len(d.Endpoints) != 1 {
			return v1.ErrDenied
		}
		if !withdraw {
			p, _, e := o.importProposal()
			if e != nil || p.Digest() != q.Review.Plan || q.Review.Receive.Input && !p.Review[id] {
				return v1.ErrDenied
			}
		}
		endpoint := d.Endpoints[0]
		addr, e := netip.ParseAddrPort(endpoint.Address)
		if e != nil || q.MotionPort != 0 && (q.MotionPort == addr.Port() || int(q.MotionPort) == int(addr.Port())+1) || q.Port == addr.Port() || int(q.Port) == int(addr.Port())+1 {
			return v1.ErrInvalid
		}
		if q.MotionAddress != "" && !sameMotionNetwork(addr.Addr(), q.MotionAddress) {
			return v1.ErrInvalid
		}
		addr = netip.AddrPortFrom(addr.Addr(), q.Port)
		listener := endpoint.Kind == "bind"
		if !listener && endpoint.Kind != "dial" {
			return v1.ErrInvalid
		}

		if q.Allocation != nil {
			if _, e = o.ledgerRoute(q, state.Document, listener); e != nil {
				return e
			}
		}
		if q.Intent == "activate" && (!state.Committed || state.Retired) {
			if reason := o.desktopCutoverBlock(q.Review); reason != "" {
				result.Code = reason
				return v1.ErrDenied
			}
		}
		var decision appsettings.LayoutDecision
		if q.Layout != nil {
			decision, route, e = reviewedLayout(state, q)
			if e != nil {
				return e
			}
		} else if q.Revision > 1 {
			route = state.Document.Spaces[state.Document.Active].Routes[v1.SeedID("route", state.Document.Active+state.Document.Local)]
		}
		approved := q.Approval
		q.Approval = ""
		data, e := json.Marshal(q)
		if e != nil {
			return e
		}
		if q.Layout != nil {
			data = append(data, decision.Digest()...)
		} else if q.Revision > 1 || q.Group != nil {
			data = append(data, state.Digest...)
		}
		sum := sha256.Sum256(data)
		digest := hex.EncodeToString(sum[:])
		if approved == "" {
			result = localapi.CutoverResult{Overlap: control.EdgeOverlap{Local: route.From.Span, Remote: route.To.Span}, Code: "review", Edge: string(route.From.Edge), Approval: digest}
			if q.Group != nil {
				result.Group = o.groupStatus(state)
			}
			return nil
		}
		if q.PauseMotion && !o.groupStatus(state).PauseEligible {
			return v1.ErrDenied
		}
		if approved != digest {
			return v1.ErrDenied
		}
		// Never gate bilateral withdrawal on rollout eligibility.
		if !withdraw && q.Intent != "rollback" && q.Intent != "rollback-v4" && !o.rolloutAllows(q.Review.Peer) {
			return v1.ErrDenied
		}
		if q.Intent == "input" || q.GroupSession() {
			// Launch under the decision gate, but wait for its journal lock
			// to be released before the session opens its own journal.
			ready := make(chan struct{})
			approved := false
			finishAdmission = func(ok bool) {
				approved = ok
				close(ready)
			}
			return o.startNativePair(ctx, q, addr.String(), listener, &result, func() bool { <-ready; return approved })
		}
		result.Code = "peer_unconfirmed"
		raw, e := cutoverSocket(ctx, addr.String(), listener)
		if e != nil {
			return e
		}
		defer raw.Close()
		stop := context.AfterFunc(ctx, func() { raw.Close() })
		defer stop()
		run := PairRun{inputV4: q.InputV4(), decisionOnly: true, Withdraw: withdraw, Sending: true, Review: q.Review, Operation: q.Operation, Stage: q.Stage}
		if q.Layout != nil {
			run.Layout = &decision.Change
		}
		if q.Group != nil {
			run.V3 = &GroupRun{Command: *q.Group}
		}
		l, e := o.preparePair(ctx, raw, run, j)
		if e != nil {
			return e
		}
		if q.Layout != nil {
			if e = agreeLayout(l.WorkspaceChannel, listener, j, decision.Change, q.Review.Plan, l.check); e != nil {
				return e
			}
			result.Code = "layout_committed"
			return nil
		}
		if l.doc.Revision != q.Revision {
			return v1.ErrStale
		}
		if q.Group != nil {
			a := transport.Agreement{Command: *q.Group, Intent: q.Intent, Phase: "review", Pair: q.Operation, Digest: state.Digest}
			if q.InputV4() {
				a.InputBase = state.InputBase()
			}
			if e = l.AgreeInput(a, listener, q.InputV4()); e != nil {
				return e
			}
			if e = l.check(); e != nil {
				return e
			}
			done := j.CompletedChange(q.Intent, *q.Group)
			if !done {
				if e = j.PrepareChange(q.Intent, *q.Group); e != nil {
					return e
				}
			}
			a.Phase = "prepared"
			if e = l.AgreeInput(a, listener, q.InputV4()); e != nil {
				return e
			}
			if e = l.check(); e != nil {
				return e
			}
			if !done {
				if e = j.FinishChange(q.Intent, *q.Group); e != nil {
					return e
				}
				// A v3 queue sample cannot qualify the replacement path in v4.
				if q.InputV4() {
					o.positions.Store(nil)
				}
			}
			a.Phase = "done"
			if e = l.AgreeInput(a, listener, q.InputV4()); e != nil {
				return e
			}
			result.Code = q.Intent + "_done"
			result.Group = o.groupStatus(j.State())
			return nil
		}
		return agreeCutover(l, q, listener, &result)
	})
	if finishAdmission != nil {
		finishAdmission(err == nil)
		if err != nil {
			return localapi.CutoverResult{Code: "blocked"}
		}
	}
	if err != nil && (result.Group != nil || result.Code == "activated" || result.Code == "withdrawn" || result.Code == "layout_committed") {
		return localapi.CutoverResult{Code: "replay"}
	}
	return result
}

func cutoverSocket(ctx context.Context, address string, listener bool) (net.Conn, error) {
	if listener {
		ln, err := new(net.ListenConfig).Listen(ctx, "tcp", address)
		if err != nil {
			return nil, err
		}
		defer ln.Close()
		stop := context.AfterFunc(ctx, func() { ln.Close() })
		defer stop()
		return ln.Accept()
	}
	for {
		conn, err := new(net.Dialer).DialContext(ctx, "tcp", address)
		if err == nil {
			return conn, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// Match the new phases before either side writes. Only this local process
// chooses the intent. A peer cannot authorize a transition by itself.
func agreeCutover(l *pairLink, q localapi.CutoverRequest, listener bool, result *localapi.CutoverResult) error {
	j := l.journal
	digest, err := l.doc.PairDigest()
	if err != nil {
		return err
	}
	withdraw := q.Intent == "withdraw"
	source := l.doc.Local
	if !listener {
		source = l.doc.Other()
	}
	m := transport.PairDecision{Version: 1, Phase: "activate-v1", Operation: q.Operation, Digest: digest, Source: source, Floor: q.Revision}
	if withdraw {
		m.Phase = "retire-v1"
	}
	if _, err = l.ExchangePair(m, listener); err != nil {
		return err
	}
	if err = l.check(); err != nil {
		return err
	}
	result.Code = "replay"
	s := j.State()
	if withdraw && s.Retired {
		if s.Digest != digest {
			return v1.ErrStale
		}
	} else if err = j.Prepare(q.Operation, q.Review.Plan, q.Stage, l.doc); err != nil {
		return err
	}
	m.Phase, m.Floor = "activation-prepared", j.State().Floor
	if withdraw {
		m.Phase = "retirement-prepared"
	}
	floor, err := l.ExchangePair(m, listener)
	if err != nil {
		return err
	}
	if err = l.check(); err != nil {
		return err
	}
	if withdraw {
		if !s.Retired {
			if err = j.Retire(q.Operation, q.Stage); err != nil {
				return err
			}
		}
		m.Phase = "retirement-done"
	} else {
		if err = j.Commit(digest, floor); err != nil {
			return err
		}
		m.Phase = "activation-done"
	}
	m.Floor = floor
	if _, err = l.ExchangePair(m, listener); err != nil {
		return err
	}
	result.Code = "activated"
	if withdraw {
		result.Code = "withdrawn"
	}
	return nil
}

func sameMotionNetwork(old netip.Addr, address string) bool {
	next, err := netip.ParseAddr(address)
	if err != nil || !old.Is4() || !next.Is4() || old == next || !(old.IsPrivate() && next.IsPrivate() || old.IsLoopback() && next.IsLoopback()) {
		return false
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		prefix, e := netip.ParsePrefix(a.String())
		if e == nil && prefix.Bits() > 0 && prefix.Contains(old) && prefix.Contains(next) {
			return true
		}
	}
	return false
}
