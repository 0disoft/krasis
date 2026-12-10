package localapi

type InputSwitchPhase string
type InputSwitchReason string

const (
	SwitchReleasing              InputSwitchPhase = "RELEASING"
	SwitchConnecting             InputSwitchPhase = "CONNECTING"
	SwitchWaitingLocalPermission InputSwitchPhase = "WAITING_LOCAL_PERMISSION"
	SwitchWaitingPeerPermission  InputSwitchPhase = "WAITING_PEER_PERMISSION"
	SwitchPeerPermissionExpired  InputSwitchPhase = "PEER_PERMISSION_EXPIRED"
	SwitchStopping               InputSwitchPhase = "STOPPING"
	SwitchConnected              InputSwitchPhase = "CONNECTED"
	SwitchLocal                  InputSwitchPhase = "LOCAL"
	SwitchRecoveryRequired       InputSwitchPhase = "RECOVERY_REQUIRED"
)

const (
	SwitchLocalPermissionExpired  InputSwitchReason = "local_permission_expired"
	SwitchRemotePermissionExpired InputSwitchReason = "peer_permission_expired"
	SwitchConnectionTimeout       InputSwitchReason = "connection_timeout"
	SwitchCancelled               InputSwitchReason = "cancelled"
	SwitchTargetChanged           InputSwitchReason = "target_changed"
	SwitchConnectionUnavailable   InputSwitchReason = "connection_unavailable"
	SwitchReleaseFailed           InputSwitchReason = "release_failed"
	SwitchSessionFailed           InputSwitchReason = "session_failed"
)

// InputSwitchStatus is a read-only projection for the local desktop. It never
// grants input or extends a local or remote permission.
type InputSwitchStatus struct {
	Target string            `json:"target"`
	Phase  InputSwitchPhase  `json:"phase"`
	Reason InputSwitchReason `json:"reason,omitempty"`
}
