package peerupdate

import (
	"encoding/json"
	"io"
	"net/http"
	"runtime"
	"time"

	"github.com/0disoft/krasis/internal/keyboardstate"
)

// PackageUpdateChannel is linked into the agent shipped by the APT repository.
var PackageUpdateChannel string

// PeerInfo is exchanged only inside the pinned mutually authenticated channel.
type PeerInfo struct {
	Shelf                *ShelfOffer          `json:"shelf,omitempty"`
	ShelfWant            string               `json:"shelfWant,omitempty"`
	UpdateReconnected    bool                 `json:"updateReconnected,omitempty"`
	Desktop              *DesktopUpdate       `json:"desktop,omitempty"`
	ClipboardReceipt     string               `json:"clipboardReceipt,omitempty"`
	Features             PeerCapabilities     `json:"features,omitzero"`
	Keyboard             *keyboardstate.State `json:"keyboard,omitempty"`
	KeyboardAgeMillis    int64                `json:"keyboardAgeMillis,omitempty"`
	UpdateID             string               `json:"updateID,omitempty"`
	UpdateState          string               `json:"updateState,omitempty"`
	Clipboard            bool                 `json:"clipboard,omitempty"`
	ClipboardID          string               `json:"clipboardID,omitempty"`
	ClipboardSize        int                  `json:"clipboardSize,omitempty"`
	ClipboardFormat      string               `json:"clipboardFormat,omitempty"`
	Protocol             int                  `json:"protocol"`
	Generation           int                  `json:"generation"`
	Revision             string               `json:"revision"`
	UpdateChannel        string               `json:"updateChannel,omitempty"`
	RetrySession         string               `json:"retrySession,omitempty"`
	InputState           string               `json:"inputState,omitempty"`
	MaintenanceIdle      bool                 `json:"maintenanceIdle,omitempty"`
	MaintenanceChallenge string               `json:"maintenanceChallenge,omitempty"`
	MaintenanceEcho      string               `json:"maintenanceEcho,omitempty"`
	Platform             string               `json:"platform,omitempty"`
	Allowed              bool                 `json:"allowed"`
}

// Leave room for the newline added by json.Encoder. The optional hint
// must never cause an otherwise valid legacy status to exceed 2 KiB.
func (info PeerInfo) MarshalJSON() ([]byte, error) {
	type wire PeerInfo
	data, err := json.Marshal(wire(info))
	if err == nil && info.UpdateReconnected && len(data) >= 2048 {
		info.UpdateReconnected = false
		data, err = json.Marshal(wire(info))
	}
	if err == nil && info.RetrySession != "" && len(data) >= 2048 {
		info.RetrySession = ""
		return json.Marshal(wire(info))
	}
	return data, err
}

type peerObservation struct {
	sampled           time.Time
	retrySince        time.Time
	receiptAt         time.Time
	info              PeerInfo
	at                time.Time
	idleAt            time.Time
	inputWaitingSince time.Time
	challenge         string
	challengeAt       time.Time
	responseEcho      string
}

func (m *Manager) info(peer string) PeerInfo {
	allowed, id, size, format, legacyFiles := m.ClipboardPayloadInfo(peer)
	info := PeerInfo{Protocol: 2, Generation: m.generation, Revision: m.revision, Allowed: m.permitted(peer), Clipboard: allowed, ClipboardID: id, ClipboardSize: size, ClipboardFormat: format}
	if PackageUpdateChannel == "APT" {
		info.UpdateChannel = PackageUpdateChannel
	}
	info.Platform = runtime.GOOS
	if m.WorkspaceRuntime != nil {
		info.Features.Workspace = m.WorkspaceRuntime()
	}
	info.Features.RecoveryName = m.recoverySuggestion(peer, time.Now())
	info.Features.ClipboardAccess = m.clipboardAccessForPeer(peer, time.Now())
	switch info.Platform {
	case "linux", "windows":
		info.Features.Layout = "HORIZONTAL"
		info.Features.VerticalLayout = m.VerticalLayout
		if info.Features.VerticalLayout && m.WorkspaceLayoutHints != nil {
			info.Features.OverlapAvailable = true
			info.Features.Placement, info.Features.EdgeProfile, info.Features.InputEdge = m.WorkspaceLayoutHints(peer)
			if info.Platform == "windows" && info.Features.InputEdge.Valid() && m.InputSwitchReady != nil {
				info.Features.InputSwitchReady = m.InputSwitchReady(peer)
			}
		}
		info.Features.ImageClipboard = true
		info.Features.DeviceFiles = m.generation >= FileTransferGeneration
		info.Features.DeviceFileResume = m.generation >= FileResumeGeneration
		info.Features.DeviceFilePacing = m.generation >= filePacingGeneration
		info.Features.DeviceFileLarge = m.generation >= LargeFileGeneration
		info.Features.DeviceFileBatch = m.generation >= FileBatchGeneration
	}
	if info.UpdateChannel == "APT" {
		info.Features.ReleaseUpdates = "APT"
	} else if info.Platform == "windows" {
		info.Features.ReleaseUpdates = "APP"
	}
	if m.PeerInputState != nil {
		info.InputState, info.RetrySession = m.PeerInputState(peer)
	}
	if m.MaintenanceIdle != nil {
		info.MaintenanceIdle = m.MaintenanceIdle(peer)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expireStagedLocked(time.Now())
	age := time.Since(m.keyboard.at)
	if !m.keyboard.at.IsZero() && age >= 0 && age < keyboardLifetime && m.keyboard.state.Valid() {
		state := m.keyboard.state
		info.Keyboard, info.KeyboardAgeMillis = &state, age.Milliseconds()
	}
	m.shelfInfoLocked(peer, &info)
	peerGeneration := m.peers[peer].info.Generation
	if m.generation >= DesktopUpdateGeneration && peerGeneration >= DesktopUpdateGeneration {
		info.Desktop = m.desktopUpdate.fresh(time.Now())
		info.UpdateReconnected = info.Desktop != nil && peer != "" && m.desktopUpdate.peer == peer && m.generation >= UpdateEvidenceGeneration && peerGeneration >= UpdateEvidenceGeneration
	}
	if allowed && m.generation >= clipboardReceiptGeneration && peerGeneration >= clipboardReceiptGeneration {
		info.ClipboardReceipt = m.imageReceipt(peer, time.Now())
	}
	if !supportsClipboardPayload(peerGeneration, format, legacyFiles) {
		info.ClipboardID, info.ClipboardSize, info.ClipboardFormat = "", 0, ""
	}
	if m.status.Peer == peer && m.status.State == "APPLY_FAILED" {
		info.UpdateID, info.UpdateState = m.status.ID, m.status.State
	}
	return info
}
func readPeerInfo(reader io.Reader) (PeerInfo, error) {
	var info PeerInfo
	data, err := io.ReadAll(io.LimitReader(reader, 2049))
	if err != nil || len(data) > 2048 {
		return info, ErrDenied
	}
	if json.Unmarshal(data, &info) != nil || info.Protocol != 2 || info.Generation < 21 || info.Generation > 1000000 || (info.Revision != "" && !validID(info.Revision, 40)) {
		return PeerInfo{}, ErrDenied
	}
	if info.InputState != InputReconnecting || !validID(info.RetrySession, 32) {
		info.RetrySession = ""
	}
	if info.MaintenanceChallenge != "" && !validID(info.MaintenanceChallenge, 32) ||
		info.MaintenanceEcho != "" && !validID(info.MaintenanceEcho, 32) {
		return PeerInfo{}, ErrDenied
	}
	if info.KeyboardAgeMillis < 0 || info.KeyboardAgeMillis > keyboardLifetime.Milliseconds() || (info.Keyboard != nil && !info.Keyboard.Valid()) || (info.Keyboard == nil && info.KeyboardAgeMillis != 0) {
		return PeerInfo{}, ErrDenied
	}
	if !supportsClipboardPayload(info.Generation, info.ClipboardFormat, info.ClipboardSize <= legacyMaxClipboardFileBytes) {
		return PeerInfo{}, ErrDenied
	}
	limit := clipboardPayloadLimit(info.ClipboardFormat)
	if info.ClipboardSize < 0 || info.ClipboardSize > limit ||
		(info.ClipboardID != "" && !validID(info.ClipboardID, 32)) ||
		(info.ClipboardFormat != "" && (info.ClipboardID == "" || info.ClipboardSize == 0)) {
		return PeerInfo{}, ErrDenied
	}
	if (info.UpdateState != "" && info.UpdateState != "APPLY_FAILED") ||
		(info.UpdateState != "" && !validID(info.UpdateID, 32)) || (info.UpdateState == "" && info.UpdateID != "") {
		return PeerInfo{}, ErrDenied
	}
	if info.Generation < ShelfGeneration || info.Shelf != nil && !info.Shelf.valid() {
		info.Shelf = nil
	}
	if info.Generation < ShelfGeneration || !validID(info.ShelfWant, 32) {
		info.ShelfWant = ""
	}
	return info, nil
}
func (m *Manager) observePeer(peer string, info PeerInfo) {
	m.observePeerExchange(peer, info, time.Time{}, false)
}

func (m *Manager) observePeerExchange(peer string, info PeerInfo, checked time.Time, request bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.peers == nil {
		m.peers = map[string]peerObservation{}
	}
	now := time.Now()
	wasOnline := m.peers.workspace(peer, now).Online
	previous := m.peers.record(peer, info, checked, request, now)
	if !wasOnline && !m.closed {
		for wake, target := range m.onlineWatchers {
			if target == peer {
				select {
				case wake <- struct{}{}:
				default:
				}
			}
		}
	}
	if info.Features.DeviceFiles && (!wasOnline || !previous.Features.DeviceFiles) {
		m.files.wakeQueue()
	}
	if previous.Clipboard != info.Clipboard || previous.ClipboardID != info.ClipboardID || previous.ClipboardFormat != info.ClipboardFormat || previous.ClipboardSize != info.ClipboardSize {
		m.clipboardChanged()
	}
	if reason := m.updateService.observePeerLocked(peer, info); reason != "" {
		m.retireOfferLocked(reason)
	}
}

// record returns the prior observation for cross-service change detection.
func (directory peerDirectory) record(peer string, info PeerInfo, checked time.Time, request bool, now time.Time) PeerInfo {
	old := directory[peer]
	previous := old.info
	if previous.ClipboardReceipt != info.ClipboardReceipt {
		old.receiptAt = now
	}

	idleAt := old.idleAt
	// The connector requires a prompt answer to its own request. The listener
	// requires the challenge it sent in the previous response. Clipboard and
	// delayed status messages never extend the lifetime of idle evidence.
	if !info.MaintenanceIdle || previous.Generation != info.Generation || previous.Revision != info.Revision {
		idleAt = time.Time{}
	}
	if !request && !checked.IsZero() {
		old.responseEcho = info.MaintenanceChallenge
		if age := now.Sub(checked); info.MaintenanceIdle && age >= 0 && age <= 400*time.Millisecond && !checked.Before(idleAt) {
			idleAt = checked
		}
	}
	if request && info.MaintenanceEcho != "" && info.MaintenanceEcho == old.challenge {
		age := now.Sub(old.challengeAt)
		if info.MaintenanceIdle && age >= 0 && age <= 3*time.Second {
			idleAt = old.challengeAt
		}
		old.challenge, old.challengeAt = "", time.Time{}
	}
	agentChanged := previous.Generation != info.Generation || previous.Revision != info.Revision
	// Track transitions even when multiple exchanges fall between watcher ticks.
	if info.InputState != InputReconnecting {
		old.retrySince = time.Time{}
	} else if old.retrySince.IsZero() || agentChanged || now.Sub(old.at) > 6*time.Second ||
		info.RetrySession != "" && info.RetrySession != previous.RetrySession {
		old.retrySince = now
	} else if info.RetrySession == "" {
		// A large status may omit the optional ID. It is not a new episode.
		info.RetrySession = previous.RetrySession
	}
	// Keep the first waiting observation across repeated status responses and
	// its corresponding expiry. A refresh alone cannot make an old prompt new.
	sampled := now
	if !checked.IsZero() {
		sampled = checked
	}
	switch {
	case info.InputState == InputWaitingPermission:
		if previous.InputState != InputWaitingPermission || agentChanged {
			old.inputWaitingSince = sampled
		}
	case info.InputState != InputPermissionExpired || agentChanged || sampled.Before(old.inputWaitingSince) ||
		(previous.InputState != InputWaitingPermission && previous.InputState != InputPermissionExpired):
		old.inputWaitingSince = time.Time{}
	}
	old.info, old.at, old.idleAt, old.sampled = info, now, idleAt, sampled
	directory[peer] = old
	return previous
}

// Archive cleanup stays with the manager that owns the open root and readers.
func (u *updateService) observePeerLocked(peer string, info PeerInfo) string {
	if u.status.Peer != peer {
		return ""
	}
	u.status.PeerGeneration = info.Generation
	u.status.PeerRevision = info.Revision
	if u.status.State == "DELIVERED" || u.status.State == "TRANSFER_UNKNOWN" || u.status.State == "RESTART_UNCONFIRMED" {
		if info.UpdateState == "APPLY_FAILED" && info.UpdateID == u.status.ID && info.UpdateID != "" {
			u.status.State = "PEER_APPLY_FAILED"
		} else if u.status.Revision != "" && info.Revision == u.status.Revision && info.Generation == u.status.Generation {
			u.status.State = "UPDATED"
		}
	}
	if u.out == nil || u.out.peer != peer {
		return ""
	}
	var reason string
	if info.Generation < MinPeerUpdateGeneration {
		reason = "PEER_UNSUPPORTED"
	} else if !info.Allowed {
		reason = "PEER_NOT_ALLOWED"
	} else if err := compareVersion(info.Generation, info.Revision, u.status.Generation, u.status.Revision); err != nil {
		reason = FailureCode(err)
	}
	return reason
}
func (m *Manager) failOffer(peer, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.out != nil && m.out.peer == peer {
		m.retireOfferLocked(reason)
	}
}
func (m *Manager) progress(peer, id, state string, n, total int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.Peer == peer && m.status.ID == id {
		if state == "SENDING" && (m.out == nil || m.out.id != id) {
			return
		}
		m.status.State = state
		m.status.Bytes = n
		m.status.Total = total
	}
}

type progressReader struct {
	io.Reader
	update func(int64)
	n      int64
}

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.n += int64(n)
	r.update(r.n)
	return n, err
}

func (m *Manager) exchangeStatus(client *http.Client, request *http.Request, peer string) bool {
	ok, _ := m.exchangeStatusResult(client, request, peer)
	return ok
}

// Discovery starts only after transport failure. An authenticated HTTP
// rejection or temporary lane contention must retain its normal meaning.
func (m *Manager) exchangeStatusResult(client *http.Client, request *http.Request, peer string) (ok, transportFailed bool) {
	checked := time.Now()
	response, err := client.Do(request)
	if err != nil {
		m.failOffer(peer, "PEER_UNREACHABLE")
		return false, true
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		// A shared handler slot is temporarily occupied. Keep the queued archive
		// and its deadline, but require a fresh successful preflight before sending.
		return false, false
	}
	if response.StatusCode != http.StatusOK {
		reason := "PEER_UNREACHABLE"
		if response.StatusCode == http.StatusNotFound {
			reason = "PEER_UNSUPPORTED"
		}
		if response.StatusCode == http.StatusForbidden {
			reason = "PEER_NOT_ALLOWED"
		}
		m.failOffer(peer, reason)
		return false, false
	}
	info, err := readPeerInfo(response.Body)
	if err != nil {
		m.failOffer(peer, "PEER_UNSUPPORTED")
		return false, false
	}
	m.observePeerExchange(peer, info, checked, false)
	return true, false
}
