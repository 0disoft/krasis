//go:build workspace_preview && (linux || windows)

package residentagent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/agent"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/peer"
	"github.com/0disoft/krasis/internal/transport"
	"github.com/0disoft/krasis/internal/wininput"
)

// A dedicated, single-generation channel. Never take the input write gate
// here: it can be waiting for a position receipt behind a stalled move.
type releaseLane struct {
	raw        net.Conn
	reader     *transport.Reader
	writer     *transport.Writer
	generation transport.InputV4Result
}

func (s *nativePairSource) tryRelease(ctx context.Context, l *pairLink, r PairRun, j *appsettings.PairJournal, a transport.Agreement) *releaseLane {
	a.Phase = "release"
	m := s.extraPath(ctx, r, j, func(m *pairLink) error {
		if m.Peer != l.Peer {
			return transport.ErrPeerAuthentication
		}
		return m.AgreeInput(a, s.listener, true)
	})
	if m == nil {
		return nil
	}
	data, err := json.Marshal(a)
	if err != nil {
		m.raw.Close()
		return nil
	}
	sum := sha256.Sum256(data)
	return &releaseLane{raw: m.raw, reader: m.Reader, writer: m.Writer, generation: transport.InputV4Result{
		Binding: [16]byte(sum[:16]), Entry: a.Command.Expected + 1, Path: 1,
	}}
}

func (l *releaseLane) send(kind transport.InputV4Outcome, stop bool) error {
	r := l.generation
	r.Outcome = kind
	if stop {
		r.Event = 1
	}
	f, err := r.Frame()
	if err != nil {
		return err
	}
	return l.writer.WriteFrame(f)
}

func (l *releaseLane) receive(kind transport.InputV4Outcome) (bool, error) {
	f, err := l.reader.ReadFrame()
	if err != nil {
		return false, err
	}
	r := l.generation
	r.Outcome = kind
	if r.Check(f) == nil {
		return false, nil
	}
	// A final user stop must not turn into an automatic reconnect if the
	// ordinary disconnect frame was stuck in the input stream.
	r.Event = 1
	return true, r.Check(f)
}

var errGenerationCanceled = errors.New("peer canceled input generation")

func (l *releaseLane) guard(run agent.SessionRunner) agent.SessionRunner {
	return func(parent context.Context, c agent.Config, d agent.Dependencies) (agent.Result, error) {
		ctx, cancel := context.WithCancelCause(parent)
		defer cancel(context.Canceled)
		received := make(chan error, 1)
		go func() {
			stop, err := l.receive(transport.InputCancel)
			switch {
			case err != nil:
				cancel(err)
			case stop:
				cancel(peer.ErrPeerDisconnectRequested)
			default:
				cancel(errGenerationCanceled)
			}
			received <- err
		}()
		sent := make(chan error, 1)
		notify := sync.OnceFunc(func() {
			go func() {
				// Both peers cancel first. Bound the whole exchange even when
				// the control connection itself has failed.
				err := l.raw.SetDeadline(time.Now().Add(2 * transport.FrameWriteTimeout))
				if err == nil {
					err = l.send(transport.InputCancel, errors.Is(context.Cause(parent), errLocalDisconnect))
				}
				if err != nil {
					l.raw.Close()
				}
				sent <- err
			}()
		})
		observer := c.TerminationObserver
		c.TerminationObserver = func(v agent.SessionTermination) {
			if v.Trigger {
				notify()
			}
			if observer != nil {
				observer(v)
			}
		}
		result, runErr := run(ctx, c, d)
		notify()
		err := errors.Join(<-sent, <-received)
		if err != nil || errors.Is(runErr, agent.ErrRecoveryUnverified) || result.FinalState != control.StateLocal || !result.Recovery.Verified() {
			return result, errors.Join(runErr, err, agent.ErrRecoveryUnverified)
		}
		// RunSession has joined the workers and verified the empty pressed
		// ledger. Only now can this endpoint attest OS release to its peer.
		stop := errors.Is(context.Cause(parent), errLocalDisconnect) || errors.Is(runErr, wininput.ErrEmergencyRelease)
		if err = l.send(transport.InputReleased, stop); err != nil {
			return result, errors.Join(runErr, err, agent.ErrRecoveryUnverified)
		}
		remoteStop, err := l.receive(transport.InputReleased)
		if err != nil {
			return result, errors.Join(runErr, err, agent.ErrRecoveryUnverified)
		}
		if remoteStop {
			runErr = errors.Join(runErr, peer.ErrPeerDisconnectRequested)
		}
		return result, runErr
	}
}
