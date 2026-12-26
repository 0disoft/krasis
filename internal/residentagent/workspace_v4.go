//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"net/netip"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/wininput"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func (s *nativePairSource) openInputV4(ctx context.Context, l *pairLink, r PairRun, j *appsettings.PairJournal, a transport.Agreement) (*transport.PeerConnection, error) {
	s.replace = false
	var offer transport.MotionOptions
	if s.q.MotionPort != 0 {
		offer = transport.MotionOffer(s.listener, s.q.ReplaceMotion, !wininput.IsWaylandSession())
		if s.q.PauseMotion && !wininput.IsWaylandSession() && s.o.pauseEligible(s.q.Group.Group, s.q.Revision) {
			offer |= transport.PauseMotion | transport.ConfirmMotionEnd
		}
		if s.q.MotionAddress != "" {
			offer |= transport.MoveMotionAddress
		}
	}
	options, e := l.NegotiateMotion(s.listener, offer, false)
	if e != nil {
		return nil, e
	}
	var motion *transport.PeerConnection
	if options&transport.SeparatePath != 0 {
		motion = s.tryMotion(ctx, l, r, j, a)
		if motion == nil {
			options = 0
		}
		var err error
		options, err = l.NegotiateMotion(s.listener, options, true)
		if options&transport.SeparatePath == 0 && motion != nil {
			motion.Close()
			motion = nil
		}
		if err != nil {
			return nil, err
		}
	}
	// Only a peer which returned the new bit in both exchanges expects
	// a third connection. Reuse the reviewed port after the motion handshake.
	var lane *releaseLane
	if motion != nil && options&transport.IndependentRelease != 0 {
		lane = s.tryRelease(ctx, l, r, j, a)
		if lane == nil {
			options = 0
		}
		options, e = l.NegotiateMotion(s.listener, options, true)
		if e != nil || options&transport.IndependentRelease == 0 {
			motion.Close()
			motion = nil
			if lane != nil {
				lane.raw.Close()
				lane = nil
			}
			if e != nil {
				return nil, e
			}
		}
	}
	if e = l.check(); e != nil {
		if lane != nil {
			lane.raw.Close()
		}
		if motion != nil {
			motion.Close()
		}
		return nil, e
	}
	conn, e := l.NativeInputV4(s.prepared.edge, s.prepared.overlap, l.doc, *s.q.Group, motion)
	if e == nil && motion != nil {
		s.releaseLane = lane
		send, receive := options.Directions(s.listener)
		credits := lane != nil && options&transport.AppliedMotionCredits != 0 && options&transport.ConfirmEveryClick != 0
		if credits && (send || receive) && options&transport.ReplaceMotionPath != 0 {
			conn.EnablePathReplacement(func(parent context.Context, proof string) (*transport.PeerConnection, error) {
				decision := a
				decision.InputBase = proof
				candidate := s.tryMotion(parent, l, r, j, decision)
				if candidate == nil {
					return nil, transport.ErrPeerAuthentication
				}
				return candidate, nil
			})
			if options&transport.MoveMotionAddress != 0 {
				snapshot := j.State()
				decision := a
				decision.InputBase = "motion-address-v1/" + s.q.MotionAddress
				target, _ := netip.ParseAddr(s.q.MotionAddress)
				s.addressSession = conn
				conn.PrepareMotionAddress(func(parent context.Context) *transport.PeerConnection {
					old, err := netip.ParseAddrPort(s.address)
					if err != nil || !sameMotionNetwork(old.Addr(), target.String()) {
						return nil
					}
					return s.motionAt(parent, l, r, j, decision, target, snapshot)
				})
			}
		}
		conn.EnableMotionRanges(send, receive, options&transport.ConfirmEveryClick != 0, credits)
		if credits && send && receive && options&transport.ReplaceMotionPath != 0 && options&transport.PauseMotion != 0 {
			stats := s.o.positions.Load()
			s.pause = conn.EnableMotionPause(stats.paused.Store, options&transport.ConfirmMotionEnd != 0)
			s.pause.Gate().Dropped = func() { stats.droppedUntil.Store(time.Now().Add(3 * time.Second).UnixNano()) }
		}
		if credits && receive {
			s.creditReceiver = conn
		}
		s.replace = receive
	}
	if e != nil && motion != nil {
		if lane != nil {
			lane.raw.Close()
		}
		motion.Close()
	}
	return conn, e
}

// Optional path failure is resolved on the primary before any input is sent.
// Never substitute a different peer, address or generation.
func (s *nativePairSource) tryMotion(parent context.Context, l *pairLink, r PairRun, j *appsettings.PairJournal, a transport.Agreement) *transport.PeerConnection {
	addr, err := netip.ParseAddrPort(s.address)
	if err != nil {
		return nil
	}
	return s.motionAt(parent, l, r, j, a, addr.Addr(), j.State())
}
func (s *nativePairSource) motionAt(parent context.Context, l *pairLink, r PairRun, j *appsettings.PairJournal, a transport.Agreement, ip netip.Addr, state appsettings.PairState) *transport.PeerConnection {
	var motion *transport.PeerConnection
	if s.extraAt(parent, r, j, ip, state, func(m *pairLink) error {
		var err error
		motion, err = l.JoinMotion(m.WorkspaceChannel, a, s.listener, s.prepared.edge, s.prepared.overlap, m.doc, *s.q.Group)
		return err
	}) == nil {
		return nil
	}
	return motion
}

func (s *nativePairSource) extraPath(parent context.Context, r PairRun, j *appsettings.PairJournal, join func(*pairLink) error) *pairLink {
	addr, err := netip.ParseAddrPort(s.address)
	if err != nil {
		return nil
	}
	return s.extraAt(parent, r, j, addr.Addr(), j.State(), join)
}
func (s *nativePairSource) extraAt(parent context.Context, r PairRun, j *appsettings.PairJournal, ip netip.Addr, state appsettings.PairState, join func(*pairLink) error) *pairLink {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	raw, err := cutoverSocket(ctx, netip.AddrPortFrom(ip, s.q.MotionPort).String(), s.listener)
	if err != nil {
		return nil
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	m, err := s.o.openPair(ctx, raw, r, j, state, nil)
	if err == nil && m.check() == nil && m.Peer == s.prepared.peer {
		err = join(m)
	} else {
		err = v1.ErrDenied
	}
	if !stop() || err != nil || raw.SetDeadline(time.Time{}) != nil {
		raw.Close()
		return nil
	}
	return m
}
