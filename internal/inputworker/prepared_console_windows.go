//go:build windows

package inputworker

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0disoft/krasis/internal/handoff"
	"golang.org/x/sys/windows"
)

// Preparation owns the job and the SYSTEM-only control pipe. No lease,
// agent input pipe or agent image is transferred until the existing bootstrap.
type preparedConsole struct {
	worker         *ConsoleWorker
	control        *pipeConn
	pid            uint32
	session        uint32
	profile        handoff.StartupProfile
	preparedAt     time.Time
	warmState      atomic.Uint32 // 0: unbound, 1: claimed once, 2: retired, 3: expired
	warmTimer      *time.Timer
	nativePrepared bool
	bootstrapBegun atomic.Bool
	closeOnce      sync.Once
	closeErr       error
}

// A passive presentation launches its own bounded owner. Keep the unbound input
// child for the next lease; its existing expiry/session checks still apply.
func takeInputPreparation(next **preparedConsole, lease Lease) *preparedConsole {
	if lease.Presentation {
		return nil
	}
	candidate := *next
	*next = nil
	return candidate
}

// Only the installed service can prepare an unbound child. It receives no
// agent pipe, lease or input. The ordinary launch API stays agent-only.
func prepareServiceConsole(ctx context.Context, installation *Installation, digest [sha256.Size]byte) (*preparedConsole, error) {
	p, err := prepareUnboundServiceConsole(ctx, installation, digest)
	if err != nil {
		return nil, err
	}
	// Expiry can only destroy an unbound child. Claim and expiry race through
	// one atomic state; the callback can never close an active input lease.
	p.warmTimer = time.AfterFunc(preparedConsoleWindow, func() {
		_ = p.expireUnbound()
	})
	return p, nil
}

// Both speculative and cold preparation create the same unbound child. Launch
// is owned by the genuine installed SYSTEM service, not by an agent lease.
// Agent/session authority is freshly checked before bootstrap transfers input
// handles; no authority result from this launch can be reused there.
func prepareUnboundServiceConsole(ctx context.Context, installation *Installation, digest [sha256.Size]byte) (prepared *preparedConsole, result error) {
	if ctx == nil || ctx.Err() != nil || installation == nil {
		return nil, ErrAuthority
	}
	_, service, err := installation.digests()
	if err != nil || service != digest {
		return nil, ErrAuthority
	}
	owner, err := pinServiceLaunchOwner(installation, digest)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := owner.Close(); err != nil {
			result = errors.Join(result, ErrAuthority, err, prepared.close())
			prepared = nil
		}
	}()
	return prepareConsoleMode(ctx, true, func(prepare func(windows.Handle, uint32) error) (*ConsoleWorker, error) {
		return launchManagedConsoleMode(ctx, digest, prepare, installation, preparedInputConsole, owner.check)
	})
}

func preparedConsoleFresh(age time.Duration, session, current uint32, alive bool) bool {
	return preparedConsoleHealth(age, session, current, alive) == handoff.PreparationUsed
}

func (p *preparedConsole) claim(ctx context.Context) bool {
	return p.claimDecision(ctx) == handoff.PreparationUsed
}

func (p *preparedConsole) claimDecision(ctx context.Context) handoff.PreparationDecision {
	if p == nil {
		return handoff.PreparationNoCandidate
	}
	if ctx == nil || ctx.Err() != nil {
		return handoff.PreparationCancelled
	}
	if p.warmTimer == nil {
		return handoff.PreparationUnusable
	}
	if !p.warmState.CompareAndSwap(0, 1) {
		if p.warmState.Load() == 3 {
			return handoff.PreparationExpired
		}
		return handoff.PreparationClaimLost
	}
	p.warmTimer.Stop()
	age := time.Since(p.preparedAt)
	if p.worker == nil || p.control == nil || p.pid == 0 {
		return handoff.PreparationUnusable
	}
	p.worker.mu.Lock()
	unusable := p.worker.closed || p.worker.retiring || p.worker.process == 0
	p.worker.mu.Unlock()
	if unusable {
		return handoff.PreparationUnusable
	}
	decision := preparedConsoleHealth(age, p.session, windows.WTSGetActiveConsoleSessionId(), !p.worker.exited())
	if decision != handoff.PreparationUsed {
		return decision
	}
	if ctx.Err() != nil {
		return handoff.PreparationCancelled
	}
	p.profile.Prepared, p.profile.PreparedAgeMicros = true, uint32(age.Microseconds())
	return handoff.PreparationUsed
}

func (p *preparedConsole) retireUnbound() error {
	return p.retireUnboundState(2)
}

func (p *preparedConsole) expireUnbound() error {
	return p.retireUnboundState(3)
}

func (p *preparedConsole) retired() bool { return p != nil && p.warmState.Load() >= 2 }

func (p *preparedConsole) retireUnboundState(state uint32) error {
	if p == nil || !p.warmState.CompareAndSwap(0, state) {
		return nil
	}
	return p.closeOwned()
}

type consoleLauncher func(func(windows.Handle, uint32) error) (*ConsoleWorker, error)

func prepareAgentConsole(ctx context.Context, agent *Authority, digest [sha256.Size]byte, installation *Installation) (*preparedConsole, error) {
	return prepareConsole(ctx, func(prepare func(windows.Handle, uint32) error) (*ConsoleWorker, error) {
		return launchManagedConsole(ctx, agent, digest, prepare, installation)
	})
}

// A cold installed input lease needs the same native pair as a warm candidate.
// Permit its unbound children as soon as the owned control pipe connects,
// overlapping their loading with parent/service bootstrap authentication.
// Capture and passive presentation never acquire native input children.
func prepareLeaseConsole(ctx context.Context, agent *Authority, digest [sha256.Size]byte, installation *Installation, lease Lease) (*preparedConsole, error) {
	if !nativeLeasePreparation(installation != nil, lease) {
		return prepareAgentConsole(ctx, agent, digest, installation)
	}
	if ctx == nil || ctx.Err() != nil || agent == nil || agent.kind != authorityAgent || agent.check(false) != nil {
		return nil, ErrAuthority
	}
	// The child receives no agent handles or lease during this construction.
	// Match speculative preparation's service-owned launch policy rather than
	// repeating WTSQueryUserToken at each CreateProcess/Resume checkpoint.
	return prepareUnboundServiceConsole(ctx, installation, digest)
}

func prepareConsole(ctx context.Context, launch consoleLauncher) (prepared *preparedConsole, result error) {
	return prepareConsoleMode(ctx, false, launch)
}

func prepareConsoleMode(ctx context.Context, native bool, launch consoleLauncher) (prepared *preparedConsole, result error) {
	if ctx == nil || ctx.Err() != nil || launch == nil {
		return nil, ErrAuthority
	}
	p := &preparedConsole{}
	accepted := false
	defer func() {
		if !accepted {
			if closeErr := p.close(); closeErr != nil {
				result = errors.Join(result, ErrRecovery, closeErr)
			}
		}
	}()
	started := time.Now()
	worker, err := launch(func(_ windows.Handle, pid uint32) error {
		p.pid, p.session = pid, windows.WTSGetActiveConsoleSessionId()
		var err error
		p.control, err = makePipeACL(workerPipeName(pid), "D:P(A;;GA;;;SY)")
		return err
	})
	p.profile.Record(handoff.ServiceLaunch, time.Since(started))
	if err != nil {
		return nil, inputServiceAt("input-prepare-launch", err)
	}
	p.worker = worker
	startup, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	started = time.Now()
	err = p.control.connect(startup)
	p.profile.Record(handoff.ServiceChildConnect, time.Since(started))
	if err != nil || startup.Err() != nil {
		return nil, inputServiceAt("input-prepare-connect", errors.Join(ErrAuthority, err, startup.Err()))
	}
	if native {
		if err := p.sendPreparedServiceImage(startup); err != nil {
			return nil, inputServiceAt("input-prepare-image", err)
		}
		if err := p.beginNativePreparation(startup); err != nil {
			return nil, err
		}
	}
	p.preparedAt = time.Now()
	accepted = true
	return p, nil
}

func (prepared *preparedConsole) close() error {
	if prepared == nil {
		return nil
	}
	prepared.warmState.Store(2)
	if prepared.warmTimer != nil {
		prepared.warmTimer.Stop()
	}
	return prepared.closeOwned()
}

func (prepared *preparedConsole) closeOwned() error {
	prepared.closeOnce.Do(func() {
		if prepared.nativePrepared && !prepared.bootstrapBegun.Load() {
			// An unbound pair has no input journal. Ask its exact parent to
			// retire both native processes before accepting its final receipt.
			if err := prepared.retireNativePreparation(); err != nil {
				prepared.closeErr = observeInputPreparationExit(errors.Join(ErrRecovery, err), prepared.worker.reportExit)
			} else {
				prepared.worker.confirmNativeRetirement()
			}
		}
		if prepared.control != nil {
			prepared.closeErr = errors.Join(prepared.closeErr, inputServiceAt("input-close-control", prepared.control.Close()))
		}
		if prepared.worker != nil {
			prepared.closeErr = errors.Join(prepared.closeErr, inputServiceAt("input-close-worker", prepared.worker.Close()))
		}
	})
	return prepared.closeErr
}

var nativePreparationFrame = [8]byte{'K', 'R', 'N', '1', 1, 0, 0, 0}

// The exact process and verified image are both owned by this unpublished
// ConsoleWorker. If delivery fails, retiring it closes the remote duplicate.
func (p *preparedConsole) sendPreparedServiceImage(ctx context.Context) error {
	var actual uint32
	if ctx.Err() != nil || windows.GetNamedPipeClientProcessId(p.control.handle, &actual) != nil || actual != p.pid || actual == 0 ||
		p.worker.image == nil || !nativeParentAlive(p.worker.process) {
		return ErrAuthority
	}
	deadline, _ := ctx.Deadline()
	if err := p.control.SetWriteDeadline(deadline); err != nil {
		return err
	}
	var handle windows.Handle
	if err := windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(p.worker.image.Fd()), p.worker.process, &handle, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return err
	}
	var data [8]byte
	binary.BigEndian.PutUint64(data[:], uint64(handle))
	return writeInputServiceFrame(p.control, data[:])
}

// This prefix is read only after the kernel pipe owner and SCM service match.
func readPreparedServiceImage(reader io.Reader) (*os.File, error) {
	var data [8]byte
	if _, err := io.ReadFull(reader, data[:]); err != nil {
		return nil, err
	}
	value := binary.BigEndian.Uint64(data[:])
	if value == 0 || uint64(uintptr(value)) != value || windows.Handle(value) == windows.InvalidHandle {
		return nil, ErrProtocol
	}
	return os.NewFile(uintptr(value), "prepared-input-service-image"), nil
}

// Launch rejection/cancellation must remain child-free. Only after the exact
// journal owner connects does the service permit native process creation.
func (p *preparedConsole) beginNativePreparation(ctx context.Context) error {
	if ctx == nil || ctx.Err() != nil || p == nil || p.worker == nil || p.control == nil {
		return inputServiceAt("input-prepare-permit", ErrAuthority)
	}
	if err := p.control.SetWriteDeadline(time.Now().Add(startupTimeout)); err != nil {
		return inputServiceAt("input-prepare-permit", err)
	}
	p.nativePrepared = true
	p.worker.expectNativeChild()
	if err := writeInputServiceFrame(p.control, nativePreparationFrame[:]); err != nil {
		return inputServiceAt("input-prepare-permit", errors.Join(ErrRecovery, err))
	}
	return inputServiceAt("input-prepare-permit", p.control.SetWriteDeadline(time.Time{}))
}

func awaitNativePreparation(reader io.Reader) error {
	var frame [8]byte
	if _, err := io.ReadFull(reader, frame[:]); err != nil {
		return err
	}
	if frame != nativePreparationFrame {
		return ErrProtocol
	}
	return nil
}

func (p *preparedConsole) retireNativePreparation() error {
	if p == nil || p.control == nil || p.worker == nil {
		return inputServiceAt("input-retire-validation", ErrRecovery)
	}
	return retireInputPreparation(p.control, workerAuthenticatedFrame, unboundRetiredFrame)
}
