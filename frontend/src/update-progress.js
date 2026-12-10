const notices = {
  CHECKING: 'workspace_update_checking',
  DOWNLOADING: 'workspace_update_downloading',
  INSTALLING: 'workspace_update_installing',
  RESTARTING: 'workspace_update_restarting',
  WAITING_SAFE_APPLY: 'workspace_update_waiting_apply',
  WAITING_SAFE_RESTART: 'workspace_update_waiting_restart',
  WAITING_DESKTOP: 'desktop_recovery_waiting',
  VERIFYING_AGENT: 'workspace_update_verifying_agent',
  AGENT_UNVERIFIED: 'workspace_update_agent_unverified',
  NO_SAVED_CONNECTION: 'workspace_update_no_saved',
  RECONNECTING: 'workspace_update_reconnecting',
  WAITING_PERMISSION_LOCAL: 'input_permission_local',
  WAITING_PERMISSION_PEER: 'input_permission_peer',
  PERMISSION_EXPIRED: 'input_permission_retry_help',
  PERMISSION_EXPIRED_PEER: 'workspace_update_peer_permission_expired',
  RECONNECTED: 'workspace_update_reconnected',
  OUTCOME_UNKNOWN: 'workspace_update_unconfirmed',
  NOT_RESUMED: 'workspace_update_not_resumed',
  FAILED: 'workspace_update_failed',
  CANCELLED: 'workspace_update_cancelled',
};

export function validUpdatePhase(phase) {
  return typeof phase === 'string' && Object.hasOwn(notices, phase);
}

export function workspaceUpdatePhase(snapshot) {
  // g602 and earlier desktop bindings provide the original fields only.
  const phase = snapshot.updatePhase || snapshot.updateStage ||
    (snapshot.code === 'desktop_recovery_waiting' ? 'WAITING_DESKTOP' : snapshot.updateOutcome);
  // An earlier timeout can remain in the observation history after the peer recovers.
  if (snapshot.state === 'CONNECTED' && ['WAITING_PERMISSION_LOCAL', 'WAITING_PERMISSION_PEER', 'PERMISSION_EXPIRED', 'PERMISSION_EXPIRED_PEER'].includes(phase)) return '';
  return phase || '';
}

export function workspaceUpdateNotice(snapshot) {
  const phase = workspaceUpdatePhase(snapshot);
  return validUpdatePhase(phase) ? notices[phase] : '';
}
