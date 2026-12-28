//go:build windows && desktop

package workspacehost

import (
	"context"
	"errors"
	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/releaseupdate"
	"os"
	"sync"
	"time"
)

type ReleaseSnapshot struct {
	State           string `json:"state"`
	Generation      int    `json:"generation"`
	ReadyGeneration int    `json:"readyGeneration"`
}
type releaseState struct {
	feedGeneration      int
	discovery           string
	gate                sync.Mutex
	value               ReleaseSnapshot
	directory, revision string
	readyGeneration     int
	wake                chan struct{}
	cancel              context.CancelFunc
	checkPending        bool
	manualCheck         bool
	installPending      bool
	cancelledByUser     bool
	recheckAfterCancel  bool
}

func (s *WorkspaceService) ReleaseStatus() ReleaseSnapshot {
	s.release.gate.Lock()
	defer s.release.gate.Unlock()
	if s.release.checkPending || s.release.recheckAfterCancel {
		return ReleaseSnapshot{State: "CHECKING", ReadyGeneration: s.release.readyGeneration}
	}
	value := s.release.value
	value.ReadyGeneration = s.release.readyGeneration
	return value
}
func (s *WorkspaceService) CheckRelease() ReleaseSnapshot {
	return s.queueReleaseCheck(true)
}

func (s *WorkspaceService) queueReleaseCheck(manual bool) ReleaseSnapshot {
	s.release.gate.Lock()
	defer s.release.gate.Unlock()
	if s.release.value.State == "APPLYING" {
		return s.release.value
	}
	if s.release.wake == nil {
		return ReleaseSnapshot{State: "FAILED"}
	}
	if s.release.cancelledByUser && (s.release.checkPending || s.release.cancel != nil || s.release.value.State == "CHECKING" || s.release.value.State == "DOWNLOADING") {
		// The canceled context cannot be revived. Keep one explicit follow-up
		// until this worker finishes, instead of coalescing it into canceled work.
		if !s.release.recheckAfterCancel {
			s.release.manualCheck = manual
		}
		s.release.recheckAfterCancel = true
		return ReleaseSnapshot{State: "CHECKING", ReadyGeneration: s.release.readyGeneration}
	}
	if s.release.checkPending {
		return ReleaseSnapshot{State: "CHECKING", ReadyGeneration: s.release.readyGeneration}
	}
	if s.release.value.State == "CHECKING" || s.release.value.State == "DOWNLOADING" {
		value := s.release.value
		value.ReadyGeneration = s.release.readyGeneration
		return value
	}
	select {
	case s.release.wake <- struct{}{}:
	default:
	}
	s.release.manualCheck = manual
	s.release.checkPending = true
	s.release.cancelledByUser = false
	return ReleaseSnapshot{State: "CHECKING", ReadyGeneration: s.release.readyGeneration}
}
func (s *WorkspaceService) InstallRelease() ReleaseSnapshot {
	s.settingsGate.Lock()
	defer s.settingsGate.Unlock()
	settings, err := appsettings.Load(os.Getenv("LOCALAPPDATA"))
	if err != nil || !settings.AutoUpdate {
		return s.ReleaseStatus()
	}
	s.release.gate.Lock()
	defer s.release.gate.Unlock()
	value := s.release.value
	value.ReadyGeneration = s.release.readyGeneration
	if value.State == "READY" && value.ReadyGeneration > 0 && !s.release.checkPending {
		s.release.installPending = true
		s.release.value.State = "APPLYING"
		value.State = "APPLYING"
	}
	return value
}

func (s *WorkspaceService) takeExplicitInstall() bool {
	s.release.gate.Lock()
	defer s.release.gate.Unlock()
	pending := s.release.installPending
	s.release.installPending = false
	return pending
}

// Keep the install request queued while an active transfer owns the agent.
func (s *WorkspaceService) beginExplicitInstall(generation int, filesBusy func() bool) (explicit, deferred bool) {
	s.release.gate.Lock()
	pending := s.release.installPending
	s.release.gate.Unlock()
	if !pending {
		return false, false
	}
	if filesBusy() {
		s.deferExplicitInstall(generation)
		return false, true
	}
	return s.takeExplicitInstall(), false
}

func (s *WorkspaceService) deferExplicitInstall(generation int) {
	s.release.gate.Lock()
	defer s.release.gate.Unlock()
	s.release.installPending = true
	s.release.value = ReleaseSnapshot{State: "READY", Generation: generation}
}

// Only the periodic check is deferrable. An explicit request stays on
// the independent wake channel. Older agents keep their normal schedule.
func (s *WorkspaceService) releaseBackgroundBusy() bool {
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(s.ctx, 500*time.Millisecond)
	defer cancel()
	result, err := client.Update(ctx, localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "BACKGROUND_STATUS"})
	return err == nil && result.Code == "busy"
}

func (s *WorkspaceService) releaseFilesBusy() bool {
	client, err := localapi.OpenClient(s.control)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
	defer cancel()
	result, err := client.DeviceFiles(ctx, localapi.DeviceFilesRequest{Action: "MAINTENANCE"})
	return err == nil && result.Code == "busy"
}

func (s *WorkspaceService) setRelease(state string, generation int) {
	s.release.gate.Lock()
	s.release.value = ReleaseSnapshot{State: state, Generation: generation}
	s.release.gate.Unlock()
	s.notifyUpdateChanged()
}
func (s *WorkspaceService) checkRelease() bool {
	s.release.gate.Lock()
	discovery := "AUTO"
	if s.release.checkPending && s.release.manualCheck {
		discovery = "MANUAL"
	}
	if !s.release.checkPending {
		s.release.cancelledByUser = false
	}
	s.release.checkPending = false
	select {
	case <-s.release.wake:
	default:
	}
	s.release.value = ReleaseSnapshot{State: "CHECKING"}
	s.release.gate.Unlock()
	s.notifyUpdateChanged()
	fail := func(err error, generation int) bool { return s.finishReleaseError(err, generation) }
	parent, cancel := context.WithTimeout(s.ctx, 3*time.Minute)
	defer cancel()
	s.release.gate.Lock()
	s.release.cancel = cancel
	if s.release.cancelledByUser {
		cancel()
	}
	s.release.gate.Unlock()
	defer s.finishReleaseCheck()
	if parent.Err() != nil {
		return fail(parent.Err(), 0)
	}
	s.restoreReleaseReady()
	m, envelope, err := releaseupdate.CheckSigned(parent, releaseupdate.Client(), releaseupdate.PublicKey)
	if err != nil {
		if errors.Is(err, releaseupdate.ErrUnconfigured) {
			s.setRelease("UNCONFIGURED", 0)
			return true
		}
		return fail(err, 0)
	}
	s.release.gate.Lock()
	s.release.feedGeneration = m.Generation
	s.release.gate.Unlock()
	_, _, readyGeneration := s.readyRelease()
	if readyGeneration > 0 && m.Generation <= readyGeneration {
		s.setRelease("READY", readyGeneration)
		return true
	}
	if m.Generation <= localapi.AgentGeneration {
		s.setRelease("CURRENT", 0)
		return true
	}
	s.setRelease("AVAILABLE", m.Generation)
	settings, err := appsettings.Load(os.Getenv("LOCALAPPDATA"))
	if err != nil || !settings.AutoUpdate {
		return true
	}
	s.setRelease("DOWNLOADING", m.Generation)
	// SaveReady validates the signed envelope and expands the complete bundle
	// before any cache writes. Do not expand a discarded bundle here as well.
	archive, err := releaseupdate.DownloadArchiveBytes(parent, releaseupdate.Client(), m)
	if err != nil {
		return fail(err, m.Generation)
	}
	if parent.Err() != nil {
		return fail(parent.Err(), m.Generation)
	}
	settings, err = appsettings.Load(os.Getenv("LOCALAPPDATA"))
	if err != nil || !settings.AutoUpdate {
		s.setRelease("AVAILABLE", m.Generation)
		return true
	}
	directory, _, err := releaseupdate.SaveReady(os.Getenv("LOCALAPPDATA"), envelope, archive, releaseupdate.PublicKey)
	if err != nil {
		return fail(err, m.Generation)
	}
	s.release.gate.Lock()
	s.release.directory, s.release.revision = directory, m.Revision
	s.release.readyGeneration = m.Generation
	s.release.discovery = discovery
	s.release.value = ReleaseSnapshot{State: "READY", Generation: m.Generation}
	cancelled := s.release.cancelledByUser
	if cancelled {
		s.release.value.State = "CANCELLED"
	}
	s.release.gate.Unlock()
	s.notifyUpdateChanged()
	if cancelled {
		s.log.Event("release_check_cancelled")
	}
	if err := releaseupdate.PruneReady(os.Getenv("LOCALAPPDATA"), releaseupdate.PublicKey); err != nil {
		s.log.Event("release_cache_cleanup_failed")
	}
	return true
}

func (s *WorkspaceService) finishReleaseCheck() {
	s.release.gate.Lock()
	defer s.release.gate.Unlock()
	s.release.cancel = nil
	if !s.release.recheckAfterCancel {
		return
	}
	s.release.recheckAfterCancel = false
	if s.ctx.Err() != nil {
		return
	}
	s.release.cancelledByUser = false
	s.release.checkPending = true
	select {
	case s.release.wake <- struct{}{}:
	default:
	}
}

func (s *WorkspaceService) finishReleaseError(err error, generation int) bool {
	s.release.gate.Lock()
	userCancelled := s.release.cancelledByUser
	s.release.gate.Unlock()
	if userCancelled && errors.Is(err, context.Canceled) {
		s.setRelease("CANCELLED", generation)
		s.log.Event("release_check_cancelled")
		return true
	}
	s.setRelease("FAILED", generation)
	s.log.Event("release_check_failed")
	return false
}

func (s *WorkspaceService) restoreReleaseReady() {
	directory, m, err := releaseupdate.RestoreReady(os.Getenv("LOCALAPPDATA"), releaseupdate.PublicKey, localapi.AgentGeneration)
	s.release.gate.Lock()
	defer s.release.gate.Unlock()
	if err != nil {
		s.release.directory, s.release.revision, s.release.readyGeneration = "", "", 0
		return
	}
	if s.release.revision != m.Revision || s.release.readyGeneration != m.Generation {
		s.release.discovery = "UNKNOWN"
	}
	s.release.directory, s.release.revision, s.release.readyGeneration = directory, m.Revision, m.Generation
}

func (s *WorkspaceService) readyRelease() (string, string, int) {
	s.release.gate.Lock()
	defer s.release.gate.Unlock()
	return s.release.directory, s.release.revision, s.release.readyGeneration
}

// This hint only avoids expensive archive reads. The agent rechecks both
// desktops, file activity and the session identity at the actual pause.
func (s *WorkspaceService) idleReleaseCandidate() bool {
	view := s.managed.Refresh()
	if view.State == "LOCAL" {
		return true
	}
	if view.State != "CONNECTED" {
		return false
	}
	for _, peer := range view.Peers {
		if peer.Alias != view.PeerAlias {
			continue
		}
		client, err := localapi.OpenClient(s.control)
		if err != nil {
			return false
		}
		ctx, cancel := context.WithTimeout(s.ctx, time.Second)
		defer cancel()
		v, err := client.Update(ctx, localapi.UpdateRequest{Schema: localapi.UpdateSchema, Action: "INSPECT_PROGRESS", Peer: peer.Fingerprint})
		return err == nil && v.Code == "peer_status" && v.Hold == ""
	}
	return false
}

func (s *WorkspaceService) runReleaseUpdater() {
	var nextIdleVerification time.Time
	applied := false
	defer func() {
		s.jobs.Done()
		if applied {
			s.quit()
		}
	}()
	base := os.Getenv("LOCALAPPDATA")
	s.restoreReleaseReady()
	if _, _, generation := s.readyRelease(); generation > 0 {
		s.setRelease("READY", generation)
	}
	if err := releaseupdate.PruneReady(base, releaseupdate.PublicKey); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Event("release_cache_cleanup_failed")
	}
	check := time.NewTimer(0)
	failures := 0
	defer check.Stop()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-check.C:
			settings, err := appsettings.Load(os.Getenv("LOCALAPPDATA"))
			if err == nil && settings.AutoUpdate {
				if s.releaseBackgroundBusy() {
					check.Reset(30 * time.Second)
					continue
				}
				if s.checkRelease() {
					failures = 0
				} else {
					failures++
				}
			}
			check.Reset(releaseCheckDelay(failures))
		case <-s.release.wake:
			failures = 0
			if !s.checkRelease() {
				failures = 1
			}
			if !check.Stop() {
				select {
				case <-check.C:
				default:
				}
			}
			check.Reset(releaseCheckDelay(failures))
		case <-tick.C:
			status := s.ReleaseStatus()
			if status.State == "CHECKING" || status.State == "DOWNLOADING" || status.ReadyGeneration == 0 {
				continue
			}
			pairing := s.pairs.Status()
			if pairing.Code != "ok" || pairing.Job != "" {
				if s.takeExplicitInstall() {
					s.setRelease("INSTALL_FAILED", status.ReadyGeneration)
				}
				continue
			}
			directory, revision, generation := s.readyRelease()
			launchFailed := false
			s.settingsGate.Lock()
			settings, err := appsettings.Load(os.Getenv("LOCALAPPDATA"))
			if err != nil || !settings.AutoUpdate {
				if s.takeExplicitInstall() {
					s.setRelease("INSTALL_FAILED", generation)
				}
				s.settingsGate.Unlock()
				continue
			}
			explicit, deferred := s.beginExplicitInstall(generation, s.releaseFilesBusy)
			if deferred {
				s.settingsGate.Unlock()
				continue
			}
			if !explicit && (time.Now().Before(nextIdleVerification) || !s.idleReleaseCandidate()) {
				s.settingsGate.Unlock()
				continue
			}
			s.release.gate.Lock()
			checkKind := s.release.discovery
			s.release.gate.Unlock()
			if checkKind == "" {
				checkKind = "UNKNOWN"
			}
			started := explicit
			if explicit {
				_ = appsettings.StartUpdate(base, localapi.AgentGeneration, generation, checkKind, "NOW")
				s.setRelease("APPLYING", generation)
			}
			ready, m, bundle, err := releaseupdate.ReadReadyForLaunch(base, releaseupdate.PublicKey, localapi.AgentGeneration)
			if err != nil || ready != directory || m.Revision != revision || m.Generation != generation {
				launchFailed = true
			} else if explicit {
				applied, err = s.managed.ApplyVerifiedReleaseNow(directory, revision, generation, bundle)
				launchFailed = err != nil
			} else {
				applied, err = s.managed.ApplyVerifiedReleaseWhenIdle(directory, revision, generation, bundle, func() {
					started = true
					s.setRelease("APPLYING", generation)
				})
				// Root pins deny delete sharing needed by the history writer.
				// The replacement waits for this parent before reading history.
				if started {
					_ = appsettings.StartUpdate(base, localapi.AgentGeneration, generation, checkKind, "IDLE")
				}
				launchFailed = err != nil
				if !applied && !launchFailed {
					// Incomplete idle evidence or a race with fresh input.
					nextIdleVerification = time.Now().Add(15 * time.Second)
				}
			}
			if started && !applied {
				_ = appsettings.UpdateResult(base, generation, "FAILED", true, time.Now())
			}
			if explicit && !applied && !launchFailed && s.releaseFilesBusy() {
				// A transfer can start between the initial check and the claim.
				s.deferExplicitInstall(generation)
				s.settingsGate.Unlock()
				continue
			}
			s.settingsGate.Unlock()
			if launchFailed {
				// Preserve disk evidence, but require a fresh explicit/periodic
				// verification before retrying a failed handoff.
				s.release.gate.Lock()
				s.release.readyGeneration = 0
				s.release.gate.Unlock()
				s.setRelease("FAILED", generation)
			}
			if applied {
				return
			}
			if explicit && !launchFailed {
				s.setRelease("INSTALL_FAILED", generation)
			}
		}
	}
}
