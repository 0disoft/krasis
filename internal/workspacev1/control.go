package workspacev1

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

// Binding is immutable over one ownership interval. Even an identical route
// after reconnect gets a new random session, lease and epoch.
type Binding struct {
	Workspace string `json:"workspaceId"`
	Revision  uint64 `json:"topologyRevision"`
	Term      uint64 `json:"controlTerm"`
	Session   string `json:"sessionId"`
	Lease     string `json:"leaseId"`
	Epoch     string `json:"streamEpoch"`
	Source    string `json:"physicalSource"`
	Target    string `json:"destination"`
	Route     string `json:"routeId"`
	Grant     uint64 `json:"grantRevision"`
}

func (b Binding) Valid() bool {
	for _, id := range []string{b.Workspace, b.Session, b.Lease, b.Epoch, b.Source, b.Target, b.Route} {
		if !ValidHex(id, 32) {
			return false
		}
	}
	return b.Source != b.Target && b.Term != 0 && b.Revision != 0 && b.Grant > 0 && b.Grant <= b.Revision
}
func (b Binding) Reference() [16]byte {
	raw, _ := json.Marshal(b)
	h := sha256.Sum256(raw)
	return [16]byte(h[:16])
}
func nonce() string { var buf [16]byte; rand.Read(buf[:]); return hex.EncodeToString(buf[:]) }

// Coordinator models a single serialized owner. It must be driven by a
// trusted supervisor. Network messages alone are never approval or release.
type Coordinator struct {
	mu              sync.Mutex
	doc             Document
	term            uint64
	releasedDisplay string
	active          Binding
	prepared        map[string]reservation
	stream          control.InputStream
	fault           bool
	leader          string
	deadline        time.Time
}
type reservation struct {
	binding  Binding
	previous Binding
	expires  time.Time
}

func NewCoordinator(doc Document, term uint64) (*Coordinator, error) {
	if doc.Validate() != nil || term == 0 || term == math.MaxUint64 {
		return nil, ErrInvalid
	}
	return &Coordinator{doc: doc.Clone(), leader: doc.Local, term: term, prepared: map[string]reservation{}}, nil
}

// DiscardCandidates revokes hints without changing the current input owner.
func (c *Coordinator) DiscardCandidates() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.prepared)
}

func (c *Coordinator) Prepare(route string, now time.Time) (Binding, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active.Valid() && !now.Before(c.deadline) {
		c.stop(true)
	}
	d := c.doc
	r, ok := d.Spaces[d.Active].Routes[route]
	from, to := d.Displays[r.From.Display], d.Displays[r.To.Display]
	if c.fault || c.leader == "" || !ok || !from.Confirmed || !to.Confirmed || now.IsZero() || c.term == math.MaxUint64 {
		return Binding{}, ErrDenied
	}
	previous := c.active
	source := d.Local
	if previous.Valid() {
		prior := d.Spaces[d.Active].Routes[previous.Route]
		if prior.To.Display != r.From.Display || previous.Target != from.Device {
			return Binding{}, ErrDenied
		}
	} else if c.releasedDisplay != "" {
		if c.releasedDisplay != r.From.Display {
			return Binding{}, ErrDenied
		}
		if p, ok := c.prepared[route]; ok && now.Before(p.expires) && !now.Before(p.expires.Add(-CandidateTTL)) {
			return p.binding, nil
		}
	} else if from.Device != source {
		return Binding{}, ErrDenied
	}
	g, ok := d.grant(source, to.Device)
	// No transitive grant via the middle device.
	if !ok || !g.Input || source == to.Device {
		return Binding{}, ErrDenied
	}
	b := Binding{Workspace: d.Active, Revision: d.Revision, Term: c.term + 1, Session: nonce(), Lease: nonce(), Epoch: nonce(), Source: source, Target: to.Device, Route: route, Grant: g.Revision}
	c.prepared[route] = reservation{b, previous, now.Add(CandidateTTL)}
	return b, nil
}

// Commit consumes all competing preparations. The supervisor must have
// verified the destination and obtained positive release of the former owner.
func (c *Coordinator) Commit(b Binding, now time.Time, ready, released bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active.Valid() && !now.Before(c.deadline) {
		c.stop(true)
	}
	p, ok := c.prepared[b.Route]
	if !ok || p.binding != b || p.previous != c.active || c.fault || !b.Valid() {
		return ErrStale
	}
	if !ready || !now.Before(p.expires) || now.Before(p.expires.Add(-CandidateTTL)) {
		delete(c.prepared, b.Route)
		return ErrStale
	}
	clear(c.prepared)
	if !released {
		c.stop(true)
		return ErrDenied
	}
	stream, err := control.NewInputStream(b.Session, b.Epoch)
	if err != nil {
		c.stop(true)
		return err
	}
	c.releasedDisplay = ""
	c.deadline = now.Add(LeaseTTL)
	c.term, c.active, c.stream = b.Term, b, stream
	return nil
}
func (c *Coordinator) stop(fault bool) {
	clear(c.prepared)
	c.releasedDisplay = ""
	c.active = Binding{}
	c.stream = control.InputStream{}
	c.fault = fault
}

// Release must be called on disconnect, timeouts and local intervention. Only
// the OS owner can acknowledge that all pressed state has actually cleared.
func (c *Coordinator) Release(confirmed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stop(!confirmed)
}
func (c *Coordinator) Accept(b Binding, seq uint64, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fault || b != c.active || c.active.Term == 0 {
		return ErrDenied
	}
	if now.IsZero() || !now.Before(c.deadline) {
		c.stop(true)
		return ErrDenied
	}
	next, err := c.stream.Accept(control.InputEnvelope{SessionID: b.Session, Epoch: b.Epoch, Sequence: seq})
	if err != nil {
		c.stop(true)
		return err
	}
	c.stream = next
	return nil
}

// LoseLeader retires all contexts immediately. Election after a partition is
// only allowed with explicit release acknowledgements from the entire roster.
func (c *Coordinator) LoseLeader() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.leader = ""
	c.stop(true)
}
func (c *Coordinator) RecoverLeader(term uint64, leader string, acks map[string]uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	members := c.doc.Spaces[c.doc.Active].Members
	if c.leader != "" || term <= c.term || term == math.MaxUint64 || len(acks) != len(members) {
		return ErrDenied
	}
	if _, ok := members[leader]; !ok {
		return ErrDenied
	}
	for id := range members {
		if acks[id] != term {
			return ErrDenied
		}
	}
	c.leader, c.term = leader, term
	c.stop(false)
	return nil
}

const CandidateTTL = 750 * time.Millisecond
const LeaseTTL = 2 * time.Second

func (c *Coordinator) Renew(b Binding, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fault || !b.Valid() || c.active != b {
		return ErrDenied
	}
	if now.IsZero() || !now.Before(c.deadline) {
		c.stop(true)
		return ErrDenied
	}
	c.deadline = now.Add(LeaseTTL)
	return nil
}

// Apply retires all old bindings before adopting a locally approved revision.
// A failed release latches the fault even when the update revokes access.
func (c *Coordinator) Apply(next Document, released bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if next.Local != c.doc.Local || next.Revision != c.doc.Revision+1 || next.Validate() != nil {
		return ErrInvalid
	}
	c.stop(!released)
	c.doc = next.Clone()
	if _, ok := next.Spaces[next.Active].Members[c.leader]; !ok {
		c.leader = ""
	}
	if !released || c.leader == "" {
		return ErrDenied
	}
	return nil
}

// ConfirmHandoff retires a positively released lease without losing its
// arrival display. The supervisor calls this only after durable release.
func (c *Coordinator) ConfirmHandoff(b Binding) error {
	return c.SelectHandoff(b, Binding{}, time.Time{})
}

// SelectHandoff consumes the released binding and all its competitors
// together. An expired or unrelated hint falls back to ordinary preparation.
func (c *Coordinator) SelectHandoff(b, candidate Binding, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fault || !b.Valid() || c.active != b {
		return ErrDenied
	}
	p, ok := c.prepared[candidate.Route]
	c.stop(false)
	if ok && p.binding == candidate && p.previous == b && now.Before(p.expires) && !now.Before(p.expires.Add(-CandidateTTL)) {
		p.previous = Binding{}
		c.prepared[candidate.Route] = p
	}
	c.releasedDisplay = c.doc.Spaces[c.doc.Active].Routes[b.Route].To.Display
	return nil
}

// AdvanceFloor joins the next authenticated peer's durable high-water mark
// while no stream is active.
func (c *Coordinator) AdvanceFloor(floor uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fault || c.releasedDisplay == "" || floor < c.term || floor >= math.MaxUint64-1 {
		return ErrDenied
	}
	if c.term != floor {
		clear(c.prepared)
	}
	c.term = floor
	return nil
}

// HandoffDigest binds the reviewed topology, not local UI preferences.
func (d Document) HandoffDigest() (string, error) {
	if err := d.Validate(); err != nil {
		return "", err
	}
	shared := d
	shared.Local = ""
	shared.Shortcuts = nil
	shared.SourceRevision = 0
	raw, err := json.Marshal(shared)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}

// RecoverDirect verifies the entire active roster before narrowing the
// recovered owner to one reviewed direct route for this lease.
func RecoverDirect(view, pair Document, floor, term uint64, votes map[string]uint64) (*Coordinator, error) {
	c, err := NewCoordinator(view, floor)
	if err != nil {
		return nil, err
	}
	c.LoseLeader()
	if err = c.RecoverLeader(term, pair.Local, votes); err != nil {
		return nil, err
	}
	if _, err = pair.PairDigest(); err != nil || pair.Active != view.Active || pair.Revision != view.Revision {
		return nil, ErrDenied
	}
	projected, err := view.Project(pair)
	if err != nil {
		return nil, err
	}
	c.doc = projected
	return c, nil
}
