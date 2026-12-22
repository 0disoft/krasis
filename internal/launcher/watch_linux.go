//go:build linux

package launcher

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/0disoft/krasis/internal/agentinstance"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productcli"
	"github.com/0disoft/krasis/internal/winlifecycle"
)

const (
	watchPollInterval   = 2 * time.Second
	watchMaxBackoff     = 10 * time.Second
	watchActionBudget   = 20 * time.Second
	watchResumeAttempts = 3
)

type watchClient interface {
	Status(context.Context) (localapi.Status, error)
	Trust(context.Context) (localapi.Trust, error)
	ResumeConnection(context.Context, string) (localapi.OperationResult, error)
}

type FaultRecovery func(context.Context, appsettings.Resume) bool

type watchDependencies struct {
	changed        func()
	recoverFault   FaultRecovery
	restartOnly    bool
	mayRecover     func() bool
	available      func(context.Context) (bool, error)
	loadResume     func(string) (appsettings.Resume, error)
	recoveryPaused func(string) (bool, error)
	resolveControl func(string) (string, error)
	open           func(string) (watchClient, error)
	ensure         func(context.Context, string, string) error
	wait           func(context.Context, time.Duration) error
}

func defaultWatchDependencies(ensure func(context.Context, string, string) error) watchDependencies {
	return watchDependencies{
		available:      winlifecycle.LinuxSessionReady,
		loadResume:     appsettings.LoadResume,
		recoveryPaused: appsettings.RecoveryPaused,
		resolveControl: func(localData string) (string, error) { return productcli.ResolveControlDirectory(localData, "") },
		open:           func(control string) (watchClient, error) { return localapi.OpenClient(control) },
		ensure:         ensure,
		wait:           waitContext,
	}
}

func runLinuxWatch(ctx context.Context, localData string, _ bool, ensure func(context.Context, string, string) error) error {
	if ctx == nil || localData == "" || ensure == nil {
		return errors.New("Linux watch configuration is incomplete")
	}
	lease, err := agentinstance.AcquireWatch()
	if err != nil {
		return err
	}
	defer lease.Close()
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	watchContext, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return watchWithRecoveryHints(watchContext, localData, executable, defaultWatchDependencies(ensure))
}

// WatchPackagedAgent handles missing agents and eligible terminal faults.
// A running session owns its transport retries and explicit disconnects.
func WatchPackagedAgent(ctx context.Context, localData, executable string, mayRecover func() bool, waitingForDesktop func(bool), recoverFault FaultRecovery, changed func()) error {
	lease, err := agentinstance.AcquireWatch()
	if err != nil {
		return err
	}
	defer lease.Close()
	dependencies := defaultWatchDependencies(EnsureAgent)
	dependencies.restartOnly = true
	dependencies.changed = changed
	dependencies.recoverFault = recoverFault
	dependencies.mayRecover = mayRecover
	dependencies.available = func(ctx context.Context) (bool, error) {
		ready, err := winlifecycle.LinuxSessionReady(ctx)
		waitingForDesktop(!ready && err == nil)
		return ready, err
	}
	return watchWithRecoveryHints(ctx, localData, executable, dependencies)
}

func watchWithRecoveryHints(ctx context.Context, localData, executable string, dependencies watchDependencies) error {
	if ctx == nil {
		return errors.New("Linux watch context is required")
	}
	hints, stop := winlifecycle.RecoveryHints(ctx)
	defer stop()
	dependencies.wait = func(ctx context.Context, delay time.Duration) error {
		return waitForRecovery(ctx, delay, hints)
	}
	return runWatchLoop(ctx, localData, executable, dependencies)
}

// A watcher polls the resident agent while logind remains safe so a clean peer
// EOF is recoverable without a local lifecycle transition. Probe and action
// failures back off monotonically. A failed dispatched resume is confirmed with
// a later LOCAL observation and retried at most three times per safe episode.
func runWatchLoop(ctx context.Context, localData, executable string, dependencies watchDependencies) error {
	if ctx == nil || localData == "" || executable == "" || !validWatchDependencies(dependencies) {
		return errors.New("Linux watch dependencies are incomplete")
	}
	lastState := ""
	safe := false
	resumeArmed := true
	resumeRetryPending := false
	resumeAttempts := 0
	restarted := false
	backoff := watchPollInterval
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		ready, err := dependencies.available(ctx)
		if err != nil || !ready {
			safe, resumeArmed = false, true
			resumeRetryPending, resumeAttempts = false, 0
			restarted = false
			if err != nil {
				backoff *= 2
				if backoff > watchMaxBackoff {
					backoff = watchMaxBackoff
				}
			}
		} else {
			if !safe {
				safe, resumeArmed = true, true
			}
			state, resumed, actionErr := reconcileWatch(ctx, localData, executable, resumeArmed, dependencies, &restarted)
			// Reuse the existing watcher observation. A notification carries no
			// authority or peer data and never starts another recovery attempt.
			if state != lastState && dependencies.changed != nil {
				dependencies.changed()
			}
			lastState = state
			if resumed {
				resumeArmed = false
				resumeAttempts++
				if (errors.Is(actionErr, localapi.ErrTransport) || errors.Is(actionErr, localapi.ErrUnavailable)) && resumeAttempts < watchResumeAttempts {
					resumeRetryPending = true
				} else {
					resumeRetryPending = false
				}
			}
			if state != "" && state != "LOCAL" {
				resumeArmed = true
				resumeRetryPending, resumeAttempts = false, 0
				restarted = false
			} else if !resumed && state == "LOCAL" && resumeRetryPending && resumeAttempts < watchResumeAttempts {
				resumeArmed = true
				resumeRetryPending = false
			}
			if actionErr != nil {
				err = actionErr
				backoff *= 2
				if backoff > watchMaxBackoff {
					backoff = watchMaxBackoff
				}
			} else {
				backoff = watchPollInterval
			}
		}
		delay := watchPollInterval
		if err != nil {
			delay = backoff
		}
		if err := dependencies.wait(ctx, delay); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
}

func reconcileWatch(ctx context.Context, localData, executable string, allowResume bool, dependencies watchDependencies, restarted *bool) (string, bool, error) {
	actionContext, cancel := context.WithTimeout(ctx, watchActionBudget)
	defer cancel()
	if dependencies.mayRecover != nil && !dependencies.mayRecover() {
		*restarted = false
		return "", false, nil
	}
	peer, err := dependencies.loadResume(localData)
	if err != nil || peer.ManualStop || peer.Alias == "" || peer.Fingerprint == "" {
		return "", false, err
	}
	paused, err := dependencies.recoveryPaused(localData)
	if err != nil || paused {
		return "", false, err
	}
	control, err := dependencies.resolveControl(localData)
	if err != nil {
		return "", false, err
	}
	client, status, err := readyWatchClient(actionContext, localData, executable, control, dependencies, restarted)
	if err != nil || client == nil {
		return status.State, false, err
	}
	replacedFault := false
	if status.State == "FAULTED" && dependencies.recoverFault != nil {
		trust, err := client.Trust(actionContext)
		if err != nil || !watchPeerTrusted(trust, peer.Alias, peer.Fingerprint) {
			return status.State, false, err
		}
		if !dependencies.recoverFault(actionContext, peer) {
			return status.State, false, nil
		}
		// The replacement may resume only this exact peer in this observation.
		// Never carry its authority over to a different saved target next tick.
		*restarted = false
		replacedFault = true
		client, status, err = openWatchClient(actionContext, control, dependencies.open)
		if err != nil {
			return "", false, err
		}
	}
	if status.State != "LOCAL" || (dependencies.restartOnly && !*restarted && !replacedFault) {
		return status.State, false, nil
	}
	trust, err := client.Trust(actionContext)
	if err != nil || !watchPeerTrusted(trust, peer.Alias, peer.Fingerprint) {
		return status.State, false, err
	}
	if ready, err := dependencies.available(actionContext); err != nil || !ready {
		return status.State, false, err
	}
	if !allowResume || (dependencies.mayRecover != nil && !dependencies.mayRecover()) {
		return status.State, false, nil
	}
	saved, err := dependencies.loadResume(localData)
	if err != nil || saved != peer {
		return status.State, false, err
	}
	paused, err = dependencies.recoveryPaused(localData)
	if err != nil || paused {
		return status.State, false, err
	}
	resumeContext := localapi.WithPeerFingerprint(actionContext, peer.Fingerprint)
	_, err = client.ResumeConnection(resumeContext, peer.Alias)
	return status.State, true, err
}

func readyWatchClient(ctx context.Context, localData, executable, control string, dependencies watchDependencies, restarted *bool) (watchClient, localapi.Status, error) {
	client, status, err := openWatchClient(ctx, control, dependencies.open)
	if err == nil {
		return client, status, nil
	}
	if !errors.Is(err, localapi.ErrUnavailable) && !errors.Is(err, localapi.ErrTransport) {
		return nil, localapi.Status{}, err
	}
	if ready, probeErr := dependencies.available(ctx); probeErr != nil || !ready {
		return nil, localapi.Status{}, probeErr
	}
	if dependencies.mayRecover != nil && !dependencies.mayRecover() {
		return nil, localapi.Status{}, nil
	}
	if err := dependencies.ensure(ctx, localData, executable); err != nil {
		return nil, localapi.Status{}, err
	}
	*restarted = true
	if ready, probeErr := dependencies.available(ctx); probeErr != nil || !ready {
		return nil, localapi.Status{}, probeErr
	}
	return openWatchClient(ctx, control, dependencies.open)
}

func openWatchClient(ctx context.Context, control string, open func(string) (watchClient, error)) (watchClient, localapi.Status, error) {
	client, err := open(control)
	if err != nil {
		return nil, localapi.Status{}, err
	}
	status, err := client.Status(ctx)
	if err != nil {
		return nil, localapi.Status{}, err
	}
	return client, status, nil
}

func watchPeerTrusted(trust localapi.Trust, alias, fingerprint string) bool {
	matches := 0
	for _, peer := range trust.Peers {
		if peer.Alias != alias {
			continue
		}
		if peer.Revoked || peer.Fingerprint != fingerprint {
			return false
		}
		matches++
	}
	return matches == 1
}

func validWatchDependencies(d watchDependencies) bool {
	return d.available != nil && d.loadResume != nil && d.recoveryPaused != nil && d.resolveControl != nil && d.open != nil && d.ensure != nil && d.wait != nil
}

func waitContext(ctx context.Context, delay time.Duration) error {
	return waitForRecovery(ctx, delay, nil)
}

func waitForRecovery(ctx context.Context, delay time.Duration, hints <-chan struct{}) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-hints:
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
