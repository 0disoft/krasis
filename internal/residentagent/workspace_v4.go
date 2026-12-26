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
	if e = l.check(); e != nil {
		if motion != nil {
			motion.Close()
		}
		return nil, e
	}
	conn, e := l.NativeInputV4(s.prepared.edge, s.prepared.overlap, l.doc, *s.q.Group, motion)
	if e == nil && motion != nil {
		send, receive := options.Directions(s.listener)
		conn.EnableMotionRanges(send, receive, options&transport.ConfirmEveryClick != 0)
		s.replace = receive
	}
	if e != nil && motion != nil {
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
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	raw, err := cutoverSocket(ctx, netip.AddrPortFrom(addr.Addr(), s.q.MotionPort).String(), s.listener)
	if err != nil {
		return nil
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	m, err := s.o.preparePair(ctx, raw, r, j)
	var motion *transport.PeerConnection
	if err == nil && m.check() == nil {
		motion, err = l.JoinMotion(m.WorkspaceChannel, a, s.listener, s.prepared.edge, s.prepared.overlap, m.doc, *s.q.Group)
	} else {
		err = v1.ErrDenied
	}
	if !stop() || err != nil {
		raw.Close()
		return nil
	}
	return motion
}
