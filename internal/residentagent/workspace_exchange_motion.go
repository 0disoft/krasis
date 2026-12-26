//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	v2 "github.com/0disoft/krasis/internal/workspacev2"
)

const jointFeature = "joint-motion-v1"

type motionMessage struct {
	Proposal string
	Pair     v2.MotionPair
}

// Only the authenticated old partner supplies the second local endpoint.
// The new partner then supplies the other pair. All four compare the same
// ordered digest before recording a decision.
func (p *swapRound) collect(ctx context.Context, i int, pair v2.MotionPair) (v2.MotionPair, error) {
	r, l := p.routes[i], p.links[i]
	p.missing = r.peer.CertificateSHA256
	if ctx.Err() != nil || r.check() != nil {
		return v2.MotionPair{}, v1.ErrStale
	}
	if err := l.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		return v2.MotionPair{}, err
	}
	data, err := json.Marshal(motionMessage{p.agreement.Digest, pair})
	if err != nil {
		return v2.MotionPair{}, err
	}
	send := func() error {
		return l.channel.Writer.WriteFrame(transport.Frame{Kind: transport.MessageControl, Payload: data})
	}
	if r.listener {
		if err = send(); err != nil {
			return v2.MotionPair{}, err
		}
	}
	f, err := l.channel.Reader.ReadFrame()
	if err != nil {
		return v2.MotionPair{}, err
	}
	var msg motionMessage
	if f.Kind != transport.MessageControl || len(f.Payload) > 8192 || json.Unmarshal(f.Payload, &msg) != nil || msg.Proposal != p.agreement.Digest {
		return v2.MotionPair{}, v1.ErrDenied
	}
	canonical, err := json.Marshal(msg)
	if err != nil || !bytes.Equal(canonical, f.Payload) {
		return v2.MotionPair{}, v1.ErrDenied
	}
	if !r.listener {
		err = send()
	}
	return msg.Pair, err
}

// Bind a retry to this device's exact release, never to another session
// or to a newly reconstructed report after a restart.
func (m *localMotionRelease) proof(id string) string {
	if m == nil || m.uncertain {
		return ""
	}
	b, err := json.Marshal(m.end)
	if err != nil {
		return ""
	}
	return v1.SeedID("joint-local", id+m.command.ID+string(b))
}

func (m *localMotionRelease) matches(t *appsettings.Transition) bool {
	proof := m.proof(t.Command.ID)
	return proof != "" && slices.Contains(t.Used, proof)
}

func (p *swapRound) prepare(ctx context.Context, j *appsettings.PairJournal, q localapi.CutoverRequest, local *localMotionRelease) error {
	c, a := *q.Group, *q.Allocation
	abort := q.Intent == "rollback"
	if !q.JointMotion {
		return j.PrepareExchange(c, a, abort)
	}
	s := j.State()
	if s.Outstanding {
		return v1.ErrDenied
	}
	g, k, ok := p.proposal.Member(s.Document.Local, false)
	if !ok {
		return v1.ErrDenied
	}
	if s.Transition.Command == c {
		if s.Transition.MotionConfirmed() {
			return nil
		}
		if s.Transition.AllocationDigest != "pending" || !local.matches(s.Transition) {
			return v1.ErrStale
		}
	} else {
		proof := ""
		if local != nil && local.command == s.Transition.Command && local.end.Device == s.Document.Local && local.end.Generation == g.Generation {
			proof = local.proof(c.ID)
		}
		if err := j.PrepareJoint(c, a, abort, proof); err != nil {
			return err
		}
		if proof == "" {
			return v1.ErrStale
		}
	}
	mine := 0
	if g.Target == s.Document.Local {
		mine = 1
	}
	var pairs [2]v2.MotionPair
	pairs[k][mine] = local.end
	partner, err := p.collect(ctx, 1, pairs[k])
	if err != nil {
		return err
	}
	if extra := partner[mine]; extra.Device != "" || extra.Generation != 0 || extra.Sent != 0 || extra.Received != nil {
		return v1.ErrDenied
	}
	pairs[k][1-mine] = partner[1-mine]
	pairs[1-k], err = p.collect(ctx, 0, pairs[k])
	if err != nil {
		return err
	}
	digest, ok := p.proposal.MotionDigest(pairs)
	if !ok {
		return v1.ErrDenied
	}
	p.agreement.InputBase = jointFeature + digest
	if err = p.agree(ctx, "motion-end"); err != nil {
		return err
	}
	return j.ConfirmJoint(c, digest)
}
