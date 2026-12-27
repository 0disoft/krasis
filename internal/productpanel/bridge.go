package productpanel

import (
	"context"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
)

const BridgeSchema = "krasis.desktop/v1"

// BridgeSnapshot deliberately excludes credentials, endpoint addresses and paths.
// Notice is legacy localized panel copy; native integration must map it to catalog
// codes before advertising complete localization of agent failures.
type BridgeSnapshot struct {
	ListenerStage     string                     `json:"listenerStage,omitempty"`
	LinkDown          bool                       `json:"linkDown,omitempty"`
	pendingResume     resumeTarget               // Process-local proof, never part of renderer JSON.
	agentPrepared     bool                       // Native lifecycle proof, never renderer input/output.
	InputRefreshCode  string                     `json:"inputRefreshCode,omitempty"`
	InputAttemptCode  string                     `json:"inputAttemptCode,omitempty"`
	ReconnectCode     string                     `json:"reconnectCode,omitempty"`
	ResumeState       string                     `json:"resumeState,omitempty"`
	ActiveFingerprint string                     `json:"activeFingerprint,omitempty"`
	CapturePhase      string                     `json:"capturePhase,omitempty"`
	BoundaryBlocked   string                     `json:"boundaryBlocked,omitempty"`
	RecoveredInstance string                     `json:"-"`
	UpdateOutcome     string                     `json:"updateOutcome,omitempty"`
	UpdateStage       string                     `json:"updateStage,omitempty"`
	UpdatePhase       string                     `json:"updatePhase,omitempty"`
	InputSwitch       localapi.InputSwitchStatus `json:"inputSwitch,omitzero"`
	InputState        string                     `json:"inputState,omitempty"`
	InputSetup        string                     `json:"inputSetup,omitempty"`
	InputBackend      string                     `json:"inputBackend"`
	Revision          uint64                     `json:"revision,omitempty"`
	Schema            string                     `json:"schema"`
	State             string                     `json:"state"`
	PeerAlias         string                     `json:"peerAlias"`
	StopReason        string                     `json:"stopReason,omitempty"`
	Peers             []BridgePeer               `json:"peers"`
	Code              string                     `json:"code"`
	Notice            string                     `json:"notice"`
}

type BridgePeer struct {
	InputConnected      bool   `json:"inputConnected,omitempty"`
	Online              bool   `json:"online,omitempty"`
	LastSeenMillis      int64  `json:"lastSeenMillis,omitempty"`
	OverlapAvailable    bool   `json:"overlapAvailable,omitempty"`
	EdgeProfile         string `json:"edgeProfile,omitempty"`
	VerticalLayout      bool   `json:"verticalLayout,omitempty"`
	AllowInboundControl bool   `json:"allowInboundControl,omitempty"`
	Alias               string `json:"alias"`
	Fingerprint         string `json:"fingerprint"`
	InputState          string `json:"inputState,omitempty"`
	Platform            string `json:"platform,omitempty"`
	Layout              string `json:"layout,omitempty"`
	Placement           string `json:"placement,omitempty"`
	ImageClipboard      bool   `json:"imageClipboard,omitempty"`
	DeviceFiles         bool   `json:"deviceFiles,omitempty"`
	ReleaseUpdates      string `json:"releaseUpdates,omitempty"`
	ClipboardReady      bool   `json:"clipboardReady,omitempty"`
	PeerUpdateAllowed   bool   `json:"peerUpdateAllowed,omitempty"`
}

// DesktopBridge is owned by the native window, not the input worker. Its host
// supplies the lifetime context and credential opener; neither is browser input.
// No goroutine, network listener or process restart is started here.
type DesktopBridge struct {
	lifetime context.Context
	open     func() (Client, error)
	mu       sync.Mutex
}

func NewDesktopBridge(lifetime context.Context, open func() (Client, error)) *DesktopBridge {
	return &DesktopBridge{lifetime: lifetime, open: open}
}

func (b *DesktopBridge) Refresh() BridgeSnapshot { return b.execute("refresh", "", "") }
func (b *DesktopBridge) Connect(alias, fingerprint string) BridgeSnapshot {
	return b.execute("connect", alias, fingerprint)
}
func (b *DesktopBridge) SwitchInput(alias, fingerprint string) BridgeSnapshot {
	return b.execute("switch", alias, fingerprint)
}
func (b *DesktopBridge) Resume(alias, fingerprint string) BridgeSnapshot {
	return b.execute("resume", alias, fingerprint)
}
func (b *DesktopBridge) resume(ctx context.Context, alias, fingerprint string) BridgeSnapshot {
	return b.executeContext(ctx, "resume", alias, fingerprint)
}
func (b *DesktopBridge) Disconnect() BridgeSnapshot { return b.execute("disconnect", "", "") }
func (b *DesktopBridge) PauseForMaintenance() BridgeSnapshot {
	return b.execute("maintenance_stop", "", "")
}

func bridgeFailure(code string) BridgeSnapshot {
	return BridgeSnapshot{Schema: BridgeSchema, State: "UNKNOWN", InputBackend: "UNKNOWN", Peers: []BridgePeer{}, Code: code}
}

func validBridgePeer(alias, fingerprint string) bool {
	_, err := hex.DecodeString(fingerprint)
	return alias != "" && len(alias) <= 256 && len(fingerprint) == 64 && err == nil
}

func (b *DesktopBridge) execute(action, alias, fingerprint string) BridgeSnapshot {
	if b == nil {
		return bridgeFailure("unavailable")
	}
	return b.executeContext(b.lifetime, action, alias, fingerprint)
}

func (b *DesktopBridge) executeContext(lifetime context.Context, action, alias, fingerprint string) BridgeSnapshot {
	if b == nil || lifetime == nil || b.open == nil {
		return bridgeFailure("unavailable")
	}
	// Busy is visible to callers: never queue a stale connect behind disconnect.
	if !b.mu.TryLock() {
		return bridgeFailure("busy")
	}
	defer b.mu.Unlock()
	ctx, cancel := context.WithTimeout(lifetime, 10*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return bridgeInterruption(ctx, false, false)
	}
	client, err := b.open()
	if err != nil || client == nil {
		return bridgeFailure("unavailable")
	}
	if (action == "connect" || action == "resume" || action == "switch") && !validBridgePeer(alias, fingerprint) {
		return bridgeFailure("invalid_peer")
	}
	guard := &bridgeClient{Client: client, fingerprint: fingerprint, automaticResume: action == "resume", maintenanceStop: action == "maintenance_stop"}
	if action == "maintenance_stop" {
		action = "disconnect"
	}
	if action == "resume" {
		action = "connect"
	}
	view := Execute(ctx, func() (Client, error) { return guard, nil }, action, alias)
	if ctx.Err() != nil {
		if guard.resumeCancelled {
			return bridgeFailure("cancelled") // Authoritative manual-stop refusal.
		}
		return bridgeInterruption(ctx, guard.attempted, guard.rejected)
	}
	if guard.stale {
		return bridgeFailure("stale_peer")
	}
	result := BridgeSnapshot{Schema: BridgeSchema, State: view.State, PeerAlias: view.PeerAlias, ActiveFingerprint: guard.activeFingerprint, StopReason: view.StopReason,
		ResumeState:  guard.resumeState,
		InputBackend: guard.inputBackend, BoundaryBlocked: guard.boundaryBlocked, CapturePhase: guard.capturePhase,
		Peers: []BridgePeer{}, Code: "ok", Notice: view.Notice}
	if action != "refresh" && (!guard.attempted || guard.rejected) {
		result.Code = "rejected"
	}
	if guard.switchCode != "" {
		result.Code = guard.switchCode
	}
	if result.State == "" {
		result.State = "UNKNOWN"
		result.Code = "unavailable"
	}
	if guard.trustFailed {
		result.Code = "unavailable"
	}
	if guard.uncertain {
		result.Code = "outcome_unknown"
	}
	if guard.resumeCancelled {
		result.Code = "cancelled"
	}
	if guard.resumeUnsupported {
		result.Code = "agent_incompatible"
	}
	if result.State == "FAULTED" && result.Code != "unavailable" && result.Code != "outcome_unknown" {
		result.Code = "recovery_required"
	}
	if result.State == "RECONNECTING" && result.Code == "ok" && action == "refresh" {
		if probe, ok := client.(interface {
			Diagnostics(context.Context) (localapi.Diagnostics, error)
		}); ok {
			query, done := context.WithTimeout(ctx, 300*time.Millisecond)
			diagnostics, err := probe.Diagnostics(query)
			done()
			if err == nil {
				for _, stage := range []string{"address_listener_bind_failed", "address_listener_rebound", "address_advertisement_unavailable", "address_save_failed", "address_discovery_exhausted", "address_discovery_unavailable"} {
					if diagnostics.Counters[stage] == 1 {
						result.ListenerStage = stage
						break
					}
				}
			}
			result.LinkDown = err == nil && diagnostics.Counters["local_link_down"] == 1
		}
	}
	if guard.workspaceInput != nil {
		result.InputState = guard.workspaceInput.State
	}
	if guard.inputSwitch != nil {
		result.InputSwitch = *guard.inputSwitch
	}
	for _, name := range view.Peers {
		if fp := view.Fingerprints[name]; len(fp) == 64 {
			p := BridgePeer{Alias: name, Fingerprint: fp, AllowInboundControl: guard.inbound[fp]}
			if guard.workspaceInput != nil {
				input := guard.workspaceInput.Peers[fp]
				p.InputState, p.Platform = input.State, input.Platform
				p.InputConnected, p.Online, p.LastSeenMillis = input.InputConnected, input.Online, input.LastSeenMillis
				if f := input.Features; f != nil {
					p.Layout, p.ImageClipboard, p.ReleaseUpdates = f.Layout, f.ImageClipboard, f.ReleaseUpdates
					p.DeviceFiles = f.DeviceFiles
					p.VerticalLayout, p.Placement = f.VerticalLayout, f.Placement
					p.OverlapAvailable, p.EdgeProfile = f.OverlapAvailable, f.EdgeProfile
					p.ClipboardReady, p.PeerUpdateAllowed = f.ClipboardReady, f.PeerUpdateAllowed
				}
			}
			result.Peers = append(result.Peers, p)
		}
	}
	return result
}

func bridgeInterruption(ctx context.Context, attempted, rejected bool) BridgeSnapshot {
	if attempted && !rejected {
		return bridgeFailure("outcome_unknown")
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return bridgeFailure("unavailable")
	}
	return bridgeFailure("cancelled")
}

type bridgeClient struct {
	inbound map[string]bool
	Client
	resumeState                                         string
	switchCode                                          string
	inputBackend                                        string
	boundaryBlocked, capturePhase                       string
	activeFingerprint                                   string
	workspaceInput                                      *localapi.WorkspaceInput
	inputSwitch                                         *localapi.InputSwitchStatus
	fingerprint                                         string
	stale                                               bool
	trustFailed                                         bool
	automaticResume, resumeCancelled, resumeUnsupported bool
	maintenanceStop                                     bool
	attempted, rejected, uncertain                      bool
}

func (c *bridgeClient) Trust(ctx context.Context) (localapi.Trust, error) {
	v, err := c.Client.Trust(ctx)
	if err != nil {
		c.trustFailed = true
	}
	c.inbound = make(map[string]bool, len(v.Peers))
	for _, p := range v.Peers {
		c.inbound[p.Fingerprint] = p.AllowInboundControl
	}
	return v, err
}

func (c *bridgeClient) Status(ctx context.Context) (localapi.Status, error) {
	v, err := localapi.ReadWorkspaceStatus(ctx, c.Client)
	c.workspaceInput, c.inputSwitch = nil, nil
	c.activeFingerprint = ""
	if err == nil {
		c.activeFingerprint = v.ActiveFingerprint
		c.workspaceInput, c.inputSwitch = v.WorkspaceInput, v.InputSwitch
	}
	// A successful command followed by an unreadable status is not a safe
	// pre-send failure. Retain uncertainty rather than invite another command.
	if err != nil && c.attempted && !c.rejected {
		c.uncertain = true
	}
	c.inputBackend = "UNKNOWN"
	c.resumeState = "UNKNOWN"
	if err == nil && (v.ResumeState == "SAVED" || v.ResumeState == "FAILED") {
		c.resumeState = v.ResumeState
	}
	c.capturePhase = ""
	if err == nil && v.State == "CONNECTED" && (v.CapturePhase == "DELAYED" || v.CapturePhase == "INPUT_RECOVERY" || v.CapturePhase == "MOTION_PAUSED" || v.CapturePhase == "CLICK_CANCELED") {
		c.capturePhase = v.CapturePhase
	}
	c.boundaryBlocked = ""
	if err == nil {
		switch v.BoundaryBlocked {
		case "LOCAL_MENU", "MOUSE_CAPTURE", "PRESSED_INPUT", "MOVE_SIZE":
			c.boundaryBlocked = v.BoundaryBlocked
		}
	}
	if err == nil && (v.InputBackend == "PROTECTED" || v.InputBackend == "PORTABLE") {
		c.inputBackend = v.InputBackend
	}
	return v, err
}

// Recheck the selected identity immediately before handing the alias to the
// existing agent API. The agent remains the final trust/permission authority.
func (c *bridgeClient) checkSelectedPeer(ctx context.Context, alias string) error {
	trust, err := c.Trust(ctx)
	if err != nil {
		return err
	}
	count := 0
	for _, peer := range trust.Peers {
		if peer.Alias == alias && !peer.Revoked {
			count++
			if peer.Fingerprint != c.fingerprint {
				c.stale = true
			}
		}
	}
	if count != 1 || c.stale {
		c.stale = true
		return errors.New("selected peer changed")
	}
	return nil
}

func (c *bridgeClient) Connect(ctx context.Context, alias string) (result localapi.OperationResult, err error) {
	if err := c.checkSelectedPeer(ctx, alias); err != nil {
		return result, err
	}
	c.attempted = true
	ctx = localapi.WithPeerFingerprint(ctx, c.fingerprint)
	if c.automaticResume {
		resume, ok := c.Client.(interface {
			ResumeConnection(context.Context, string) (localapi.OperationResult, error)
		})
		if !ok {
			c.attempted = false
			c.resumeUnsupported = true
			return result, ErrAgentIncompatible
		}
		result, err = resume.ResumeConnection(ctx, alias)
		c.resumeCancelled = err == nil && result.Status == "REJECTED" && result.Code == "resume_cancelled"
	} else {
		result, err = c.Client.Connect(ctx, alias)
	}
	c.uncertain = err != nil
	c.rejected = err == nil && result.Status != "COMPLETED"
	if err == nil && result.Code == "selected_peer_changed" {
		c.stale = true
	}
	return result, err
}

func (c *bridgeClient) SwitchInput(ctx context.Context, alias string) (result localapi.OperationResult, err error) {
	switcher, ok := c.Client.(interface {
		Runtime(context.Context) (localapi.RuntimeInfo, error)
		SwitchInput(context.Context, string) (localapi.OperationResult, error)
	})
	if !ok {
		c.switchCode = "agent_incompatible"
		return result, ErrAgentIncompatible
	}
	info, err := switcher.Runtime(ctx)
	if err != nil {
		c.switchCode = "unavailable"
		return result, err
	}
	if info.Generation < localapi.InputSwitchGeneration {
		c.switchCode = "agent_incompatible"
		return result, ErrAgentIncompatible
	}
	if err := c.checkSelectedPeer(ctx, alias); err != nil {
		return result, err
	}
	c.attempted = true
	result, err = switcher.SwitchInput(localapi.WithPeerFingerprint(ctx, c.fingerprint), alias)
	c.uncertain = err != nil
	c.rejected = err == nil && result.Status != "COMPLETED"
	if c.rejected {
		switch result.Code {
		case "selected_peer_changed", "peer_not_found", "peer_alias_ambiguous":
			c.switchCode = "stale_peer"
		case "connection_not_configured", "credential_unavailable":
			c.switchCode = "input_switch_target_unavailable"
		case "resume_save_failed", "input_switch_busy":
			c.switchCode = result.Code
		case "operation_cancelled":
			c.switchCode = "cancelled"
		}
	}
	return result, err
}

func (c *bridgeClient) Disconnect(ctx context.Context) (localapi.OperationResult, error) {
	if c.maintenanceStop {
		pause, ok := c.Client.(interface {
			PauseForMaintenance(context.Context) (localapi.OperationResult, error)
		})
		if !ok {
			c.resumeUnsupported = true
			return localapi.OperationResult{}, ErrAgentIncompatible
		}
		c.attempted = true
		result, err := pause.PauseForMaintenance(ctx)
		c.uncertain = err != nil
		c.rejected = err == nil && result.Status != "COMPLETED"
		return result, err
	}
	c.attempted = true
	result, err := c.Client.Disconnect(ctx)
	c.uncertain = err != nil
	c.rejected = err == nil && result.Status != "COMPLETED"
	return result, err
}
