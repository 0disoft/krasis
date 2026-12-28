//go:build windows && desktop

package workspacehost

import (
	"context"
	"github.com/0disoft/krasis/internal/launcherui"
	"github.com/0disoft/krasis/internal/launchrecord"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productlog"
	"github.com/0disoft/krasis/internal/productpanel"
	"github.com/0disoft/krasis/internal/winlifecycle"
	"github.com/wailsapp/wails/v3/pkg/application"
	"sync"
	"sync/atomic"
	"time"
)

func (s *WorkspaceService) currentLabels() desktopLabels {
	if labels := s.labels.Load(); labels != nil {
		return *labels
	}
	return desktopLocales["en"]
}

type WorkspaceService struct {
	recent            recentClipboard
	shortcuts         inputShortcuts
	reporter          updateReporter
	fileBatchFolder   batchFolderSelection
	uiReplacement     uiReplacement
	labels            atomic.Pointer[desktopLabels]
	visibleWindow     atomic.Pointer[application.WebviewWindow]
	uiReadyEpoch      atomic.Uint64
	clipboardWindow   atomic.Uintptr
	clipboardWake     chan struct{}
	release           releaseState
	settingsGate      sync.Mutex
	startupOps        *startupSettingsOps
	startAtLogin      bool
	resumeAfterUpdate bool
	updateTrayLabels  func(desktopLabels)
	shelfRequested    atomic.Bool
	base              string

	startMenuFailed        atomic.Bool
	launchRecordFailed     atomic.Bool
	recoveryFailed         atomic.Bool
	settingsRestorePending atomic.Bool
	recoveryRecordReady    bool
	recoveryMenuReady      bool
	recoverySettingsReady  bool

	ctx              context.Context
	cancel           context.CancelFunc
	control          string
	title            string
	clipGate         sync.Mutex
	clipEpoch        atomic.Uint64
	raw              *productpanel.DesktopBridge
	managed          *productpanel.DesktopLifecycle
	pairs            *productpanel.PairingBridge
	diagnostics      *productpanel.DiagnosticsBridge
	updates          *productpanel.UpdateSettingsBridge
	receiver         *productpanel.WorkspaceUpdateReceiver
	quit             func()
	done             chan struct{}
	jobs             sync.WaitGroup
	jobsMu           sync.Mutex
	jobsClosed       bool
	prepareRecovery  func() error
	prepareStartMenu func() error
	prepareSettings  func() error
	inputRefresh     func(context.Context) error
	inputSetup       func() string
	inputAttempt     func() string
	inputRecheck     func() string
	log              *productlog.Logger
}

// Display metadata only; window controls use the host's existing Wails runtime.
func (s *WorkspaceService) WindowVersion() int { return localapi.AgentGeneration }

func (s *WorkspaceService) promoteRecovery() {
	s.settingsGate.Lock()
	defer s.settingsGate.Unlock()
	if !s.recoveryRecordReady && s.prepareRecovery != nil {
		if err := s.prepareRecovery(); err != nil {
			s.launchRecordFailed.Store(true)
			s.log.Event("launch_record_" + launchrecord.RegistrationStage(err) + "_failed")
			return
		}
		s.launchRecordFailed.Store(false)
		s.recoveryRecordReady = true
		s.log.Event("launch_record_ready")
	}
	if !s.recoveryRecordReady {
		return
	}
	// Keep successful stages; retry failures only on an existing startup/recovery
	// attempt, never from renderer polling or an additional recovery loop.
	if !s.recoveryMenuReady && s.prepareStartMenu != nil {
		err := s.prepareStartMenu()
		s.startMenuFailed.Store(err != nil)
		s.recoveryMenuReady = err == nil
		if err != nil {
			s.log.Event("start_menu_registration_failed")
		}
	}
	if !s.recoverySettingsReady && s.prepareSettings != nil {
		err := s.prepareSettings()
		s.recoveryFailed.Store(err != nil)
		s.recoverySettingsReady = err == nil
		if err != nil {
			s.log.Event("app_settings_startup_failed")
		}
	}
}

// Called serially by the primary instance and ServiceStartup. Update
// handoffs can start recovery while the window and tray are being created.
func (s *WorkspaceService) startManagedLifecycle() {
	if s.done != nil {
		return
	}
	s.managed.StartupReady = s.promoteRecovery
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		hints, stop := winlifecycle.RecoveryHints(s.ctx)
		defer stop()
		s.managed.RecoveryWake = hints
		s.managed.Run()
	}()
}

func (s *WorkspaceService) ServiceStartup(context.Context, application.ServiceOptions) error {
	if s.managed != nil {
		s.startManagedLifecycle()
		s.jobs.Add(1)
		go func() {
			defer s.jobs.Done()
			for {
				select {
				case <-s.ctx.Done():
					return
				case <-s.managed.Changes():
					if app := application.Get(); app != nil && s.ctx.Err() == nil {
						app.Event.Emit("krasis:workspace-changed")
					}
				}
			}
		}()
		s.jobs.Add(1)
		go func() { defer s.jobs.Done(); s.runUIReadyReporter() }()
		s.jobs.Add(1)
		go s.runKeyboardReporter()
		s.jobs.Add(1)
		go func() {
			defer s.jobs.Done()
			launcherui.RunClipboardWorker(s.ctx, s.control, &s.clipboardWindow, &s.clipEpoch, s.clipboardWake)
		}()
		if s.receiver != nil && s.quit != nil {
			s.jobs.Add(1)
			go s.runUpdateReceiver()
		}
		if s.quit != nil {
			s.jobs.Add(1)
			go func() {
				handoff := false
				defer func() {
					s.jobs.Done()
					if handoff {
						s.quit()
					}
				}()
				handoff = s.runUIReplacement()
			}()
			s.release.wake = make(chan struct{}, 1)
			s.release.value = ReleaseSnapshot{State: "IDLE"}
			s.jobs.Add(1)
			go s.runReleaseUpdater()
		}
		s.jobs.Add(1)
		go func() {
			defer s.jobs.Done()
			runDesktopHeartbeat(s.ctx, func() {
				s.reportReleaseProgress(s.managed.Refresh())
			})
		}()
	}
	return nil
}
func (s *WorkspaceService) ServiceShutdown() error {
	// App.Run can shut services down even when normal OnShutdown hooks did not
	// run. Cancel our own workers before waiting for them in either exit path.
	s.jobsMu.Lock()
	s.jobsClosed = true
	if s.cancel != nil {
		s.cancel()
	}
	s.jobsMu.Unlock()
	if s.done != nil {
		<-s.done
	}
	s.jobs.Wait()
	s.log.Close()
	return nil
}
func (s *WorkspaceService) disconnectAsync() {
	s.startJob(func() { s.Disconnect() })
}

// Admission and shutdown share one lock so a callback cannot add work after
// the shutdown waiter has observed an empty group and closed shared resources.
func (s *WorkspaceService) startJob(run func()) bool {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	if s.jobsClosed || s.ctx != nil && s.ctx.Err() != nil {
		return false
	}
	s.jobs.Add(1)
	go func() { defer s.jobs.Done(); run() }()
	return true
}
func (s *WorkspaceService) Refresh() productpanel.BridgeSnapshot {
	if s.managed != nil {
		return s.withReleaseProgress(s.managed.Refresh())
	}
	return s.reportProgress(s.withInputSetup(s.raw.Refresh()), "IDLE")
}

func (s *WorkspaceService) withReleaseProgress(value productpanel.BridgeSnapshot) productpanel.BridgeSnapshot {
	return s.reportReleaseProgress(s.withInputSetup(value))
}

// The native heartbeat only needs cached lifecycle and update state.
func (s *WorkspaceService) reportReleaseProgress(value productpanel.BridgeSnapshot) productpanel.BridgeSnapshot {
	release := s.ReleaseStatus()
	switch {
	case release.State == "APPLYING":
		value.UpdateStage = "INSTALLING"
	case release.State == "READY" && release.ReadyGeneration > 0 &&
		(value.State == "CONNECTED" || value.State == "CONNECTING" || value.State == "RECONNECTING"):
		value.UpdateStage = "WAITING_SAFE_APPLY"
	}
	return s.reportProgress(value.WithUpdatePhase(release.State), release.State)
}

// The manual button requests fresh installation health; ordinary renderer
// polling stays cached. Neither binding installs or restarts anything.
func (s *WorkspaceService) RefreshNow() productpanel.BridgeSnapshot {
	value := s.Refresh()
	if s.inputRecheck != nil {
		value.InputSetup = s.inputRecheck()
	}
	return value
}

func (s *WorkspaceService) withInputSetup(value productpanel.BridgeSnapshot) productpanel.BridgeSnapshot {
	if s.inputSetup != nil {
		value.InputSetup = s.inputSetup()
	}
	if s.inputAttempt != nil {
		value.InputAttemptCode = s.inputAttempt()
	}
	return value
}

func (s *WorkspaceService) InputRefresh() productpanel.BridgeSnapshot {
	if s.managed == nil || s.inputRefresh == nil {
		return s.Refresh()
	}
	return s.withReleaseProgress(s.managed.RefreshProtectedInput(s.inputRefresh))
}
func (s *WorkspaceService) Connect(alias, fingerprint string) productpanel.BridgeSnapshot {
	if s.managed != nil {
		return s.withReleaseProgress(s.managed.Connect(alias, fingerprint))
	}
	return s.withInputSetup(s.raw.Connect(alias, fingerprint))
}
func (s *WorkspaceService) SwitchInput(alias, fingerprint string) productpanel.BridgeSnapshot {
	if s.managed != nil {
		v := s.managed.SwitchInput(alias, fingerprint)
		s.requestUpdatedPeerConnection(s.ctx, v, fingerprint)
		return s.withReleaseProgress(v)
	}
	v := s.raw.SwitchInput(alias, fingerprint)
	s.requestUpdatedPeerConnection(s.ctx, v, fingerprint)
	return s.withInputSetup(v)
}

func (s *WorkspaceService) Disconnect() productpanel.BridgeSnapshot {
	if s.managed != nil {
		return s.withReleaseProgress(s.managed.Disconnect())
	}
	return s.withInputSetup(s.raw.Disconnect())
}
func (s *WorkspaceService) Restart() productpanel.BridgeSnapshot {
	if s.inputSetup != nil {
		state := s.inputSetup()
		if state == "SERVICE_STOPPED" || state == "SERVICE_RECOVERY_REQUIRED" {
			return s.InputRefresh()
		}
	}
	if s.managed != nil {
		return s.withReleaseProgress(s.managed.Restart())
	}
	return s.reportProgress(s.withInputSetup(s.raw.Refresh()), "IDLE")
}

// Export locally before replacement when available. The lifecycle bounds this
// best-effort task independently of mandatory input/process ownership recovery.
func diagnose(local, control string) func(context.Context, string) error {
	return func(parent context.Context, fingerprint string) error {
		if _, err := productlog.Export(local); err != nil {
			return err
		}
		if err := parent.Err(); err != nil {
			return err
		}
		if len(fingerprint) != 64 {
			return nil
		}
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		defer cancel()
		client, err := localapi.OpenClient(control)
		if err != nil {
			return nil
		}
		result, err := client.SendDiagnostic(ctx, fingerprint)
		if err != nil || result.Code != "queued" {
			return nil
		}
		timer := time.NewTicker(250 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-timer.C:
				status, err := client.Update(ctx, localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "STATUS"})
				if err != nil || status.Status.Diagnostic != "QUEUED" {
					return nil
				}
			}
		}
	}
}

func (s *WorkspaceService) live() bool {
	return s != nil && s.managed != nil && s.pairs != nil
}
