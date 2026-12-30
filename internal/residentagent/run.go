package residentagent

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/0disoft/krasis/internal/agentinstance"
	"github.com/0disoft/krasis/internal/agentlifecycle"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/crashguard"
	"github.com/0disoft/krasis/internal/handoff"
	"github.com/0disoft/krasis/internal/launchrecord"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	"github.com/0disoft/krasis/internal/productidentity"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/runtimestall"
	"github.com/0disoft/krasis/internal/truststore"
	"github.com/0disoft/krasis/internal/wininput"
	"github.com/0disoft/krasis/internal/winlifecycle"
)

type instanceLease interface{ Close() error }

type apiServer interface {
	Run(context.Context) error
	Close(context.Context) error
}

type runDependencies struct {
	checkStart      func() error
	acquire         func() (instanceLease, error)
	bootstrap       func(string, time.Time) (productidentity.Paths, *productidentity.Identity, bool, error)
	startMonitor    agentlifecycle.StartMonitor
	listen          func(string, localapi.Operations) (apiServer, error)
	runner          SessionRunner
	pairing         PairWorkflow
	now             func() time.Time
	productAdapters bool
	log             *productlog.Logger
}

func Run(ctx context.Context, localAppData string, recovery ...string) error {
	log, err := productlog.Open(localAppData, "agent")
	if err != nil {
		return fmt.Errorf("initialize diagnostics: %w", err)
	}
	dependencies := runDependencies{
		checkStart:   crashguard.CheckPortableRecovery,
		log:          log,
		acquire:      func() (instanceLease, error) { return agentinstance.Acquire() },
		bootstrap:    productidentity.BootstrapWindows,
		startMonitor: winlifecycle.StartMonitor,
		listen: func(directory string, operations localapi.Operations) (apiServer, error) {
			return localapi.Listen(directory, operations)
		},
		now:             time.Now,
		productAdapters: true,
	}
	if len(recovery) != 0 {
		dependencies.checkStart = func() error {
			if err := crashguard.CheckPortableRecovery(); err != nil {
				return err
			}
			if !appsettings.RecoveryCurrent(localAppData, recovery[0]) {
				return errors.New("automatic recovery superseded")
			}
			return nil
		}
	}
	return run(ctx, localAppData, dependencies)
}

func run(ctx context.Context, localAppData string, dependencies runDependencies) (err error) {
	// This function owns the supplied logger, including failed startup paths.
	var instance instanceLease
	var upgrade bool
	var finishCapture func(bool)
	if dependencies.productAdapters && ctx != nil {
		ctx, finishCapture = wininput.PackageCapture(ctx, func(outgoing bool, code string) {
			_ = appsettings.UpdatePermission(localAppData, localapi.AgentGeneration, outgoing, false, code)
		})
	}
	dependencies.log.Event("process_started")
	defer func() {
		// Drain logs before releasing agent ownership so an upgrade cannot race
		// the previous process's log writer.
		if err != nil {
			dependencies.log.Event("process_failed")
		} else {
			dependencies.log.Event("process_stopped")
		}
		dependencies.log.Close()
		// All session owners have retired. The single-instance lock closes on exec.
		if finishCapture != nil {
			finishCapture(upgrade && err == nil && ctx.Err() == nil)
		}
		if instance != nil {
			err = errors.Join(err, instance.Close())
		}
	}()
	if ctx == nil || localAppData == "" || dependencies.acquire == nil || dependencies.bootstrap == nil ||
		dependencies.startMonitor == nil || dependencies.listen == nil || dependencies.now == nil {
		return errors.New("resident agent dependencies and LOCALAPPDATA are required")
	}
	instance, err = dependencies.acquire()
	if err != nil {
		return err
	}
	if dependencies.checkStart != nil {
		if err := dependencies.checkStart(); err != nil {
			return err
		}
	}

	paths, identity, _, err := dependencies.bootstrap(localAppData, dependencies.now().UTC())
	if err != nil {
		return err
	}
	lifecycle, err := agentlifecycle.Start(ctx, dependencies.startMonitor)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lifecycle.Close()) }()
	lifecycleObserved := observeLifecycleStop(lifecycle.Context(), dependencies.log.Event)
	defer func() { lifecycle.Stop(); <-lifecycleObserved }()

	trust, err := truststore.New(paths.Trust)
	if err != nil {
		return err
	}
	var identities *productidentity.Store
	operationsContext := lifecycle.Context()
	if dependencies.productAdapters {
		// Session cleanup can report a failure after lifecycle cancellation.
		// Keep recording through operations cleanup below. The deferred Close
		// runs afterward; the recorder's own lifetime and Close wait stay bounded.
		traceRecorder := runtimestall.Start(context.WithoutCancel(lifecycle.Context()), localAppData, dependencies.log.Event)
		defer traceRecorder.Close()
		if traceRecorder != nil {
			operationsContext = handoff.WithReadySampler(operationsContext, traceRecorder.SampleReady)
		}
		identities, err = productidentity.New(paths.Identity)
		if err != nil {
			return err
		}
		dependencies.pairing = &networkPairing{root: lifecycle.Context(), identity: identity, identities: identities, trust: trust}
		var captureTrace, sampleTrace func()
		var sampleGrantTrace func(time.Duration)
		if traceRecorder != nil {
			captureTrace, sampleTrace = traceRecorder.Request, traceRecorder.RequestSample
			sampleGrantTrace = traceRecorder.RequestGrantSample
		}
		dependencies.runner = productRunnerWithTrace(identities, trust, dependencies.log, captureTrace, sampleTrace, sampleGrantTrace)
	}
	operations, err := New(operationsContext, identity.Public(), dependencies.runner, dependencies.pairing, trust)
	if err != nil {
		return err
	}
	operations.log = dependencies.log
	operations.localAppData = localAppData
	if dependencies.productAdapters {
		go operations.desktopIdle.watch(lifecycle.Context())
		lifecycle.SetSessionTransitionHandler(operations.handleProtectedTransition)
		operations.inputGate = lifecycle.InputGate()
		if operations.inputGate != nil {
			operations.inputGate.SetObserver(func(ready bool) {
				code := "desktop_input_monitor_unavailable"
				if ready {
					code = "desktop_input_monitor_recovered"
				}
				dependencies.log.Event(code)
			})
		}
		operations.preflight = func(alias string) error { _, err := prepareProductConnection(identities, trust, alias); return err }
		operations.switchPreflight = func(alias, fingerprint string) error {
			_, err := prepareProductConnectionMode(identities, trust, alias, true, fingerprint)
			return err
		}
		operations.credentials = identities
		updates, updateErr := peerupdate.Open(paths.Root, localapi.AgentGeneration)
		if updateErr == nil {
			updates.Observe = dependencies.log.Event
			removed, pruneErr := updates.Prune(localAppData)
			cleanupCode := "completed"
			if pruneErr != nil {
				cleanupCode = "failed"
				dependencies.log.Event("peer_stage_cleanup_failed")
			} else {
				dependencies.log.Event("peer_stage_cleanup_completed")
			}
			if productlog.SaveCleanup(localAppData, productlog.CleanupSummary{Time: time.Now().UTC().Format(time.RFC3339Nano), Code: cleanupCode, Removed: removed}) != nil {
				dependencies.log.Event("peer_stage_cleanup_failed")
			}
			updates.VerticalLayout = verticalLayoutSupported()
			updates.WorkspaceLayoutHints = trust.WorkspaceBoundaryHints
			updates.InputSwitchReady = operations.peerBoundarySwitchReady
			operations.updates = updates
			operations.configureWorkspaceData()
			updates.ReceiveDiagnostic = func(peer string, data []byte) (string, error) {
				return productlog.SaveRemoteSupport(localAppData, peer, data)
			}
			updates.ExportDiagnostic = operations.exportDiagnosticForRequest
			updates.ExportDiagnosticContext = operations.exportDiagnosticForRequestContext
			updates.ReceiveCollection = func(peer, id string, data []byte) (string, error) {
				return productlog.SaveRemoteSupportForRequest(localAppData, peer, id, data)
			}
			updates.OpenUI = operations.openUIForPeer
			updates.ConnectPeer = operations.connectForPeer
			updates.WorkspaceRuntime = operations.workspaceRuntime
			updates.PeerInputState = operations.peerInputObservation
			updates.MaintenanceIdle = operations.advertiseMaintenanceIdle
			updates.FileInputIdle = operations.fileInputIdle
			updates.YieldFileTraffic = operations.yieldFileTraffic
			operations.peerMaintenanceIdle = updates.PeerMaintenanceIdle
			if peerupdate.PackageUpdateChannel == "APT" {
				go operations.watchAPT(operations.Context(), "/run/krasis-update/idle")
			}
			updates.UIReady = operations.uiReadySince
			defer updates.Close()
			watchCtx, stopWatch := context.WithCancel(operations.Context())
			watchDone := make(chan struct{})
			go func() {
				defer close(watchDone)
				operations.watchPeerReconnect(watchCtx)
			}()
			defer func() { stopWatch(); <-watchDone }()
			queueCtx, stopQueue := context.WithCancel(operations.Context())
			queueDone := make(chan struct{})
			go func() {
				defer close(queueDone)
				updates.RunFileQueue(queueCtx, func(ctx context.Context, peer string) bool {
					return operations.updateAuthorized(ctx, "", peer)
				})
			}()
			defer func() { stopQueue(); <-queueDone }()
			managementCtx, stopManagement := context.WithCancel(operations.Context())
			managementDone := make(chan struct{})
			go func() { defer close(managementDone); operations.maintainUpdates(managementCtx, identities, trust) }()
			defer func() { stopManagement(); <-managementDone }()
		}
	}
	server, err := dependencies.listen(paths.Control, operations)
	if err != nil {
		shutdown, cancel := context.WithTimeout(context.Background(), DefaultSessionStopTimeout)
		defer cancel()
		return errors.Join(err, operations.Close(shutdown))
	}
	if operations.updates != nil {
		if runtime.GOOS == "windows" {
			recoveryCtx, stopRecovery := context.WithCancel(operations.Context())
			recoveryDone := make(chan struct{})
			go func() {
				defer close(recoveryDone)
				if err := recoverUpdatedUI(recoveryCtx, localAppData, localapi.AgentGeneration, 30*time.Second, operations.updates.RelaunchCurrentUI, func(path, token string) error {
					if !operations.automaticUIStarted.CompareAndSwap(false, true) {
						return nil
					}
					if err := launchrecord.StartRecovery(path, token); err != nil {
						return err
					}
					dependencies.log.Event("update_ui_relaunch_requested")
					return nil
				}); err != nil && recoveryCtx.Err() == nil {
					dependencies.log.Event("update_ui_relaunch_failed")
				}
			}()
			defer func() { stopRecovery(); <-recoveryDone }()
		}
		stopClipboard := startDesktopClipboard(operations.Context(), paths, operations.updates)
		defer stopClipboard()
	}
	dependencies.log.Event("agent_ready")
	if err := serveUntilInputRetired(operations.Context(), server, operations.Close); err != nil {
		return fmt.Errorf("run resident agent local API: %w", err)
	}
	upgrade = context.Cause(operations.Context()) == errAgentUpgrade
	return nil
}

// Input workers still authenticate the agent while releasing their native
// owners. Cancel the operation root first, but keep its API/credentials alive
// until cleanup finishes (or its existing budget expires). Passing that root
// directly to Server.Run closes the API before this cleanup can start.
func serveUntilInputRetired(ctx context.Context, server apiServer, retire func(context.Context) error) error {
	serving, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.Run(serving) }()
	var serveErr error
	finished := false
	select {
	case serveErr = <-done:
		finished = true
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), DefaultSessionStopTimeout)
	defer cancel()
	retireErr := retire(shutdown)
	stop()
	closeErr := server.Close(shutdown)
	if !finished {
		serveErr = <-done
	}
	if cancellationOnly(serveErr, context.Canceled) {
		serveErr = nil
	}
	return errors.Join(serveErr, retireErr, closeErr)
}
