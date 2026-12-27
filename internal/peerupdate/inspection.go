package peerupdate

import (
	"encoding/json"
	"time"

	"github.com/0disoft/krasis/internal/appsettings"
	"github.com/0disoft/krasis/internal/control"
)

// PeerCapabilities are additive hints in the authenticated management exchange.
// Unknown fields and invalid optional values cannot break older negotiation.
type PeerCapabilities struct {
	Workspace WorkspaceRuntime `json:"workspaceV1,omitzero"`

	RecoveryName     string          `json:"recoveryName,omitempty"`
	DeviceFileLarge  bool            `json:"deviceFileLarge,omitempty"`
	ClipboardAccess  ClipboardAccess `json:"clipboardAccess,omitempty"`
	OverlapAvailable bool            `json:"overlapAvailable,omitempty"`
	EdgeProfile      string          `json:"edgeProfile,omitempty"`
	Layout           string          `json:"layout,omitempty"`
	Placement        string          `json:"placement,omitempty"`
	VerticalLayout   bool            `json:"verticalLayout,omitempty"`
	DeviceFileBatch  bool            `json:"deviceFileBatch,omitempty"`
	DeviceFilePacing bool            `json:"deviceFilePacing,omitempty"`
	DeviceFileResume bool            `json:"deviceFileResume,omitempty"`
	DeviceFiles      bool            `json:"deviceFiles,omitempty"`
	ImageClipboard   bool            `json:"imageClipboard,omitempty"`
	ReleaseUpdates   string          `json:"releaseUpdates,omitempty"`

	InputEdge        control.ScreenEdge `json:"inputEdge,omitempty"`
	InputSwitchReady bool               `json:"inputSwitchReady,omitempty"`
}

func (v *PeerCapabilities) UnmarshalJSON(data []byte) error {
	*v = PeerCapabilities{}
	var f map[string]json.RawMessage
	if json.Unmarshal(data, &f) != nil {
		return nil
	}
	var workspace WorkspaceRuntime
	if json.Unmarshal(f["workspaceV1"], &workspace) == nil && workspace.Valid() {
		v.Workspace = workspace
	}
	var name string
	if json.Unmarshal(f["recoveryName"], &name) == nil && name == appsettings.LocalName(name) {
		v.RecoveryName = name
	}
	var layout, update, placement string
	_ = json.Unmarshal(f["layout"], &layout)
	_ = json.Unmarshal(f["releaseUpdates"], &update)
	_ = json.Unmarshal(f["imageClipboard"], &v.ImageClipboard)
	_ = json.Unmarshal(f["deviceFiles"], &v.DeviceFiles)
	_ = json.Unmarshal(f["deviceFileResume"], &v.DeviceFileResume)
	_ = json.Unmarshal(f["deviceFilePacing"], &v.DeviceFilePacing)
	_ = json.Unmarshal(f["deviceFileBatch"], &v.DeviceFileBatch)
	_ = json.Unmarshal(f["deviceFileLarge"], &v.DeviceFileLarge)
	v.limitFiles(LargeFileGeneration)
	_ = json.Unmarshal(f["verticalLayout"], &v.VerticalLayout)
	var access ClipboardAccess
	if json.Unmarshal(f["clipboardAccess"], &access) == nil && access.valid() {
		v.ClipboardAccess = access
	}
	_ = json.Unmarshal(f["placement"], &placement)
	if v.VerticalLayout && (placement == "HORIZONTAL" || placement == "TOP" || placement == "BOTTOM") {
		v.Placement = placement
	}
	var inputEdge control.ScreenEdge
	if v.VerticalLayout && json.Unmarshal(f["inputEdge"], &inputEdge) == nil && inputEdge.Valid() {
		v.InputEdge = inputEdge
		_ = json.Unmarshal(f["inputSwitchReady"], &v.InputSwitchReady)
	}
	_ = json.Unmarshal(f["overlapAvailable"], &v.OverlapAvailable)
	var edgeProfile string
	if v.OverlapAvailable && json.Unmarshal(f["edgeProfile"], &edgeProfile) == nil {
		if _, _, err := control.ParseEdgeProfile(edgeProfile); err == nil {
			v.EdgeProfile = edgeProfile
		}
	}
	if layout == "HORIZONTAL" {
		v.Layout = layout
	}
	if update == "APT" || update == "APP" {
		v.ReleaseUpdates = update
	}
	return nil
}

// limitFiles intersects a peer declaration with the supported generation.
// Later capabilities never imply permission to use earlier protocol layers.
func (c *PeerCapabilities) limitFiles(g int) {
	c.DeviceFiles = c.DeviceFiles && g >= FileTransferGeneration
	c.DeviceFileResume = c.DeviceFiles && c.DeviceFileResume && g >= FileResumeGeneration
	c.DeviceFilePacing = c.DeviceFileResume && c.DeviceFilePacing && g >= filePacingGeneration
	c.DeviceFileBatch = c.DeviceFileResume && c.DeviceFileBatch && g >= FileBatchGeneration
	c.DeviceFileLarge = c.DeviceFileBatch && c.DeviceFileLarge && g >= LargeFileGeneration
}

type WorkspaceInspection struct {
	LastSeen, InputWaitingSince       time.Time
	Online                            bool
	State, Platform                   string
	Capabilities                      PeerCapabilities
	ClipboardReady, PeerUpdateAllowed bool
}

const (
	InputReconnecting      = "RECONNECTING"
	InputWaitingPermission = "WAITING_PERMISSION"
	InputPermissionExpired = "PERMISSION_EXPIRED"
	InputSendOnly          = "SEND_ONLY"
	InputSendReceive       = "SEND_RECEIVE"
)

// RetrySignal uses local observation times, never clocks supplied by peers.
type RetrySignal struct{ Seen, Since time.Time }

// ReconnectingPeers returns only the latest fresh management observations.
// Keep this hint separate from the public workspace input capabilities.
func (m *Manager) ReconnectingPeers(now time.Time) map[string]RetrySignal {
	m.mu.Lock()
	defer m.mu.Unlock()
	var peers map[string]RetrySignal
	for peer, obs := range m.peers {
		if obs.info.InputState != InputReconnecting || !m.peers.workspace(peer, now).Online {
			continue
		}
		if peers == nil {
			peers = make(map[string]RetrySignal)
		}
		peers[peer] = RetrySignal{Seen: obs.at, Since: obs.retrySince}
	}
	return peers
}

// InspectInput has a shorter freshness window than version inspection because
// permission prompts and connected input can change on the next status poll.
func (m *Manager) InspectInput(peer string, now time.Time) (state, platform string) {
	v := m.InspectWorkspace(peer, now)
	return v.State, v.Platform
}

// A single fresh authenticated observation supplies the workspace display.
// No feature or readiness bit is consulted by operation authorization.
func (m *Manager) InspectWorkspace(peer string, now time.Time) (v WorkspaceInspection) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.peers.workspace(peer, now)
}

const WorkspaceFreshness = 6 * time.Second

func (directory peerDirectory) workspace(peer string, now time.Time) (v WorkspaceInspection) {
	observation, ok := directory[peer]
	age := now.Sub(observation.at)
	if !ok || observation.at.IsZero() || age < 0 {
		return v
	}
	v.LastSeen = observation.at
	if age > WorkspaceFreshness {
		return v
	}
	v.Online = true
	switch observation.info.InputState {
	case InputWaitingPermission, InputSendOnly, InputSendReceive:
		v.State = observation.info.InputState
	case InputPermissionExpired:
		if observation.info.Platform == "linux" {
			v.State = InputPermissionExpired
		}
	}
	switch observation.info.Platform {
	case "windows", "linux":
		v.Platform = observation.info.Platform
		if v.Platform == "linux" && observation.info.UpdateChannel == "APT" {
			v.Platform = "ubuntu"
		}
	}
	v.InputWaitingSince = observation.inputWaitingSince
	v.Capabilities = observation.info.Features
	// Older cached observations can lack a generation. Keep previously
	// negotiated flags in that case, but never infer large-file support.
	if observation.info.Generation == 0 {
		v.Capabilities.DeviceFileLarge = false
	} else {
		v.Capabilities.limitFiles(observation.info.Generation)
	}
	v.ClipboardReady, v.PeerUpdateAllowed = observation.info.Clipboard, observation.info.Allowed
	return v
}

// PeerMaintenanceIdle is a short-lived hint from the authenticated status exchange.
func (m *Manager) PeerMaintenanceIdle(peer string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.peers.maintenanceIdle(peer, now)
}

func (directory peerDirectory) maintenanceIdle(peer string, now time.Time) bool {
	v, ok := directory[peer]
	age := now.Sub(v.idleAt)
	return ok && !v.idleAt.IsZero() && v.info.MaintenanceIdle && age >= 0 && age < 4*time.Second
}

// PeerInspection is a read-only observation of the authenticated management
// channel. An absent or expired observation is never evidence of being offline.
type PeerInspection struct {
	Peer          string `json:"peer"`
	State         string `json:"state"`
	Generation    int    `json:"generation"`
	Revision      string `json:"revision"`
	UpdateChannel string `json:"updateChannel,omitempty"`
	Allowed       bool   `json:"allowed"`
}

func (m *Manager) InspectPeer(peer string, now time.Time) PeerInspection {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.peers.inspect(peer, now)
}

func (directory peerDirectory) inspect(peer string, now time.Time) PeerInspection {
	v := PeerInspection{Peer: peer, State: "UNKNOWN"}
	observation, ok := directory[peer]
	if !ok || observation.at.IsZero() {
		return v
	}
	age := now.Sub(observation.at)
	if age < 0 || age > 15*time.Second {
		v.State = "STALE"
		return v
	}
	info := observation.info
	if info.Protocol != 2 || info.Generation < 21 || info.Generation > 1000000 || (info.Revision != "" && !validID(info.Revision, 40)) {
		return v
	}
	v.State = "ONLINE"
	v.Generation = info.Generation
	v.Revision = info.Revision
	v.Allowed = info.Allowed
	if info.UpdateChannel == "APT" {
		v.UpdateChannel = info.UpdateChannel
	}
	return v
}

type peerDirectory map[string]peerObservation

// WatchOnline signals a fresh authenticated appearance of this peer only.
// Unbuffered delivery lets an idle or replaced supervisor discard old hints.
// The caller owns cancellation and must unsubscribe when the session ends.
func (m *Manager) WatchOnline(peer string) (<-chan struct{}, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || !validID(peer, 64) {
		return nil, func() {}
	}
	if m.onlineWatchers == nil {
		m.onlineWatchers = make(map[chan struct{}]string)
	}
	wake := make(chan struct{})
	m.onlineWatchers[wake] = peer
	return wake, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.onlineWatchers, wake)
	}
}
