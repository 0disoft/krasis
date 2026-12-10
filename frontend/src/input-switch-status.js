const movingPhases = new Set([
  'RELEASING', 'CONNECTING', 'WAITING_LOCAL_PERMISSION', 'WAITING_PEER_PERMISSION', 'PEER_PERMISSION_EXPIRED', 'STOPPING',
]);

const notices = {
  RELEASING: 'switch_progress_releasing',
  CONNECTING: 'switch_progress_connecting',
  WAITING_LOCAL_PERMISSION: 'switch_progress_waiting_local',
  WAITING_PEER_PERMISSION: 'switch_progress_waiting_peer',
  PEER_PERMISSION_EXPIRED: 'switch_progress_peer_expired',
  STOPPING: 'switch_progress_stopping',
  CONNECTED: 'switch_progress_connected',
};

const reasons = {
  local_permission_expired: 'switch_progress_local_expired',
  peer_permission_expired: 'switch_progress_local_peer_expired',
  connection_timeout: 'switch_progress_timeout',
  cancelled: 'switch_progress_cancelled',
  target_changed: 'switch_progress_target_changed',
  connection_unavailable: 'switch_progress_unavailable',
  release_failed: 'switch_progress_release_failed',
  session_failed: 'switch_progress_session_failed',
};

export function readInputSwitchStatus(value) {
  if (!value || typeof value.target !== 'string' || !/^[a-f0-9]{64}$/.test(value.target) ||
      typeof value.phase !== 'string' || (!Object.hasOwn(notices, value.phase) && value.phase !== 'LOCAL' && value.phase !== 'RECOVERY_REQUIRED')) return null;
  return {
    target: value.target,
    phase: value.phase,
    reason: typeof value.reason === 'string' && Object.hasOwn(reasons, value.reason) ? value.reason : '',
  };
}

export function inputSwitchInProgress(value) {
  return movingPhases.has(value?.phase);
}

export function inputSwitchNotice(value) {
  if (!value) return '';
  if (value.phase === 'LOCAL') return reasons[value.reason] || 'switch_progress_unavailable';
  if (value.phase === 'RECOVERY_REQUIRED') {
    return value.reason === 'release_failed' ? reasons.release_failed : reasons.session_failed;
  }
  return notices[value.phase] || '';
}
