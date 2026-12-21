package residentagent

import (
	"context"
	"encoding/binary"
	"slices"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/transport"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

// SplitRun is a locally approved one-crossing overlay. Screens reads the
// current backend snapshot, including its hot-plug stamp. Enter belongs to
// the receiver and runs only after its lease has been committed.
type SplitRun struct {
	// Optional destination snapshots for pre-dial review. The receiver
	// always confirms its own screen again before entry.
	TargetScreens func(string) []v1.Screen
	Plan          v1.Split
	Approved      string
	X, Y          int32
	Screens       func() []v1.Screen
	Enter         func(context.Context, v1.Crossing) error
}

func (s SplitRun) segment(d v1.Document, sending bool) (v1.Segment, error) {
	digest, err := s.Plan.Digest()
	if err != nil || digest != s.Approved || s.Screens == nil || (!sending && s.Enter == nil) {
		return v1.Segment{}, v1.ErrDenied
	}
	src, dst := d.Local, d.Other()
	if !sending {
		src, dst = dst, src
	}
	pair, err := d.PairDigest()
	if err != nil || src != s.Plan.Source || !d.Permissions(src, dst).Input {
		return v1.Segment{}, v1.ErrDenied
	}
	for _, seg := range s.Plan.Segments {
		if seg.Target != dst {
			continue
		}
		if seg.PairDigest != pair || d.Displays[seg.Route.From.Display].Device != src || d.Displays[seg.Route.To.Display].Device != dst {
			return v1.Segment{}, v1.ErrStale
		}
		if sending {
			crossing, err := s.Plan.Resolve(s.X, s.Y)
			if err != nil || crossing.Target != dst {
				return v1.Segment{}, v1.ErrDenied
			}
		}
		return seg, s.confirm(seg, sending)
	}
	return v1.Segment{}, v1.ErrDenied
}

func (s SplitRun) confirm(seg v1.Segment, sending bool) error {
	if sending {
		if s.TargetScreens != nil {
			if e := v1.ConfirmScreen(seg.Screen, s.TargetScreens(seg.Target), seg.Route.To.Edge); e != nil {
				return e
			}
		}
		return v1.ConfirmScreen(s.Plan.Screen, s.Screens(), seg.Route.From.Edge)
	}
	return v1.ConfirmScreen(seg.Screen, s.Screens(), seg.Route.To.Edge)
}

// SelectSplitPeer resolves before opening any network connection.
func (s SplitRun) SelectSplitPeer() (string, error) {
	hash, err := s.Plan.Digest()
	if err != nil || hash != s.Approved || s.Screens == nil {
		return "", v1.ErrDenied
	}
	crossing, err := s.Plan.Resolve(s.X, s.Y)
	if err != nil {
		return "", err
	}
	for _, seg := range s.Plan.Segments {
		if seg.Target == crossing.Target {
			if err := s.confirm(seg, true); err != nil {
				return "", err
			}
			return crossing.Target, nil
		}
	}
	return "", v1.ErrDenied
}

func (s SplitRun) crossing(ch transport.WorkspaceChannel, sending bool, seg v1.Segment) (v1.Crossing, error) {
	rect := s.Plan.Screen.Rect
	edge := seg.Route.From.Edge
	x, y := s.X, s.Y
	// Send only an offset on the reviewed edge. The target independently
	// resolves the same pixel before accepting any control frames.
	if sending {
		along := y - rect.Top
		if edge.Vertical() {
			along = x - rect.Left
		}
		packet := []byte{1, 0, 0}
		binary.BigEndian.PutUint16(packet[1:], uint16(along))
		if err := ch.Writer.WriteFrame(transport.Frame{Kind: transport.MessageControl, Payload: packet}); err != nil {
			return v1.Crossing{}, err
		}
	} else {
		f, err := ch.Reader.ReadFrame()
		if err != nil {
			return v1.Crossing{}, err
		}
		if f.Kind != transport.MessageControl || len(f.Payload) != 3 || f.Payload[0] != 1 {
			return v1.Crossing{}, v1.ErrDenied
		}
		along := int32(binary.BigEndian.Uint16(f.Payload[1:]))
		x, y = rect.Left, rect.Top
		if edge.Vertical() {
			if along >= rect.Width {
				return v1.Crossing{}, v1.ErrDenied
			}
			x += along
			if !edge.Low() {
				y += rect.Height - 1
			}
		} else {
			if along >= rect.Height {
				return v1.Crossing{}, v1.ErrDenied
			}
			y += along
			if !edge.Low() {
				x += rect.Width - 1
			}
		}
	}
	entry, err := s.Plan.Resolve(x, y)
	if err != nil || entry.Target != seg.Target {
		return v1.Crossing{}, v1.ErrDenied
	}
	return entry, nil
}

func (s SplitRun) link(ch transport.WorkspaceChannel, listener bool, d v1.Document, r PairRun, j *appsettings.PairJournal, base *pairLink, validate func() error) (*pairLink, error) {
	seg, err := s.segment(d, r.Sending)
	if err != nil {
		return nil, err
	}
	state := j.State()
	// A hub may address an additional member of the same reviewed
	// directory. The original pair remains the fallback and owns the floor.
	branch := state.Selection == nil && state.Stage != 0 && state.Document.Active != d.Active
	if branch {
		if !r.Sending || state.ReviewedPlan != "" || state.Retired || !state.Committed ||
			state.Document.Local != d.Local || state.CurrentPlan() != r.Review.Plan || state.Stage != r.Stage ||
			!s.hasPrimary(state) {
			return nil, v1.ErrDenied
		}
	}
	if state.Pending != nil || state.Retired || state.Selection != nil && state.Outstanding {
		return nil, v1.ErrDenied
	}
	m := transport.PairDecision{Version: 1, Phase: "split-review", Digest: s.Approved, Operation: r.Operation, Source: s.Plan.Source, Floor: max(1, state.Floor)}
	if state.Selection != nil {
		m.Operation = v1.SeedID("selected-split", m.Operation+r.Scope)
	}
	if _, err = ch.ExchangePair(m, listener); err != nil {
		return nil, err
	}
	entry, err := s.crossing(ch, r.Sending, seg)
	if err != nil {
		return nil, err
	}
	if err = validate(); err != nil {
		return nil, err
	}
	if !branch && state.Selection == nil {
		if err = j.Prepare(r.Operation, r.Review.Plan, r.Stage, d); err != nil {
			return nil, err
		}
	}
	m.Phase = "split-prepare"
	floor, err := ch.ExchangePair(m, listener)
	if err != nil {
		return nil, err
	}
	if err = s.confirm(seg, r.Sending); err != nil {
		return nil, err
	}
	if err = validate(); err != nil {
		return nil, err
	}
	if err = commitRoute(j, s.Plan.Revision, s.Approved, d.Other(), floor); err != nil {
		return nil, err
	}
	m.Phase, m.Floor = "split-committed", floor
	if _, err = ch.ExchangePair(m, listener); err != nil {
		return nil, err
	}
	// Fence the live stream with the exact split revision and geometry.
	active := v1.SeedID("split", s.Approved+seg.PairDigest)
	space := d.Spaces[d.Active]
	space.Routes = map[string]v1.Route{v1.SeedID("route", active+s.Plan.Source): seg.Route}
	d.Revision = max(d.Revision, s.Plan.Revision)
	d.Active = active
	d.Spaces = map[string]v1.Space{active: space}
	if err = d.Validate(); err != nil {
		return nil, err
	}
	base.doc = d
	old := base.check
	base.check = func() error {
		if err := old(); err != nil {
			return err
		}
		return s.confirm(seg, r.Sending)
	}
	if !r.Sending {
		base.enter = func(ctx context.Context) error { return s.Enter(ctx, entry) }
	}
	return base, base.check()
}

func (s SplitRun) hasPrimary(state appsettings.PairState) bool {
	return slices.ContainsFunc(s.Plan.Segments, func(seg v1.Segment) bool {
		return seg.Target == state.Document.Other() && seg.PairDigest == state.Digest &&
			state.Document.Displays[seg.Route.From.Display].Device == state.Document.Local
	})
}
