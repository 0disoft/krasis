const readyStates = new Set(['SEND_ONLY', 'SEND_RECEIVE']);
const platformNames = { ubuntu: 'Ubuntu', linux: 'Linux', windows: 'Windows' };

export function workspaceInputDisplay(snapshot, selectedPeer, edge) {
  const local = snapshot.inputState;
  const peer = selectedPeer?.inputState;
  const platform = platformNames[selectedPeer?.platform] ?? '';
  if (['CONNECTING', 'RECONNECTING'].includes(snapshot.state) && local === 'WAITING_PERMISSION') {
    return { permission: 'local', indicator: 'waiting', platform };
  }
  if (['LOCAL', 'CONNECTING', 'RECONNECTING'].includes(snapshot.state) && peer === 'WAITING_PERMISSION') {
    return { permission: 'peer', indicator: 'waiting', platform };
  }
  if (snapshot.state !== 'CONNECTED') return { platform };
  if (!readyStates.has(local) || !readyStates.has(peer)) return { indicator: 'unknown', platform };
  if (local === peer) return { indicator: local === 'SEND_RECEIVE' ? 'both' : 'disabled', platform };
  if (!edge) return { indicator: 'unknown', platform };
  const fromLocal = peer === 'SEND_RECEIVE';
  const towardRight = fromLocal === (edge === 'RIGHT');
  return { indicator: towardRight ? 'right' : 'left', platform };
}

export function workspaceConnectionBadge(snapshot, input, canRetryPermission) {
  if (input.permission) return 'input_permission_waiting';
  if (canRetryPermission) return 'input_permission_expired';
  if (snapshot.updateStage) return 'workspace_updating';
  return snapshot.state;
}

export function workspaceConnectionNotice(snapshot, input, canRetryPermission, hasPeer) {
  if (input.permission) return input.permission === 'local' ? 'input_permission_local' : 'input_permission_peer';
  if (canRetryPermission) return 'input_permission_retry_help';
  if (snapshot.updateStage === 'INSTALLING') return 'workspace_update_installing';
  if (snapshot.updateStage === 'RESTARTING') return 'workspace_update_restarting';
  if (snapshot.code === 'desktop_recovery_waiting') return 'desktop_recovery_waiting';
  if (hasPeer && (snapshot.state === 'CONNECTING' || snapshot.state === 'RECONNECTING')) return 'workspace_peer_waiting';
  return '';
}
