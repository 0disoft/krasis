const readyStates = new Set(['SEND_ONLY', 'SEND_RECEIVE']);
const opposite = { LEFT: 'RIGHT', RIGHT: 'LEFT', TOP: 'BOTTOM', BOTTOM: 'TOP' };
const indicators = { LEFT:'left', RIGHT:'right', TOP:'up', BOTTOM:'down' };
const platformNames = { ubuntu: 'Ubuntu', linux: 'Linux', windows: 'Windows' };

export function workspaceInputDisplay(snapshot, selectedPeer, edge) {
  const local = snapshot.inputState;
  const peer = selectedPeer?.inputState;
  const platform = platformNames[selectedPeer?.platform] ?? '';
  if (['CONNECTING', 'RECONNECTING'].includes(snapshot.state) && local === 'WAITING_PERMISSION') {
    return { permission: 'local', indicator: 'waiting', platform };
  }
  if (['LOCAL', 'CONNECTING', 'RECONNECTING'].includes(snapshot.state)) {
    if (peer === 'PERMISSION_EXPIRED' && (platform === 'Ubuntu' || platform === 'Linux')) {
      return { permission: 'peer-expired', platform };
    }
    if (peer === 'WAITING_PERMISSION') {
      return { permission: 'peer', indicator: 'waiting', platform };
    }
  }
  if (snapshot.state !== 'CONNECTED') return { platform };
  if (!readyStates.has(local) || !readyStates.has(peer)) return { indicator: 'unknown', platform };
  if (local === peer) return { indicator: local === 'SEND_RECEIVE' ? 'both' : 'disabled', platform };
  if (!Object.hasOwn(opposite, edge)) return { indicator: 'unknown', platform };
  const fromLocal = peer === 'SEND_RECEIVE';
  return { indicator: indicators[fromLocal ? edge : opposite[edge]], platform };
}

// A recent peer setting may guide the UI but cannot authorize input. The
// authenticated session negotiation still verifies both selected edges.
export function workspacePlacementNotice(edge, peer) {
  if (!Object.hasOwn(opposite, edge)) return '';
  const localVertical = edge === 'TOP' || edge === 'BOTTOM';
  const remoteVertical = peer?.placement === 'TOP' || peer?.placement === 'BOTTOM';
  if (!localVertical && !remoteVertical) return '';
  if (localVertical && !peer?.verticalLayout) {
    return peer?.platform ? 'placementCheckVertical' : 'placementWaitingForPeer';
  }
  if (localVertical && !peer?.placement) return ''; // g593's opt-in preview has no selected-edge hint.
  return localVertical && remoteVertical && peer.placement === opposite[edge] ? '' : 'placementMatchVertical';
}

export function workspaceConnectionBadge(snapshot, input, canRetryPermission) {
  if (input.permission === 'local') return 'input_permission_waiting';
  if (canRetryPermission || input.permission === 'peer-expired') return 'input_permission_expired';
  if (input.permission === 'peer') return 'input_permission_waiting';
  if (snapshot.updateStage === 'INSTALLING' || snapshot.updateStage === 'RESTARTING') return 'workspace_updating';
  return snapshot.state;
}

export function workspaceConnectionNotice(snapshot, input, canRetryPermission, hasPeer) {
  if (input.permission === 'local') return 'input_permission_local';
  if (canRetryPermission) return 'input_permission_retry_help';
  if (input.permission === 'peer-expired') return 'input_permission_peer_retry_help';
  if (input.permission === 'peer') return 'input_permission_peer';
  if (snapshot.updateStage === 'INSTALLING') return 'workspace_update_installing';
  if (snapshot.updateStage === 'RESTARTING') return 'workspace_update_restarting';
  if (snapshot.updateStage === 'WAITING_SAFE_APPLY') return 'workspace_update_waiting_apply';
  if (snapshot.updateStage === 'WAITING_SAFE_RESTART') return 'workspace_update_waiting_restart';
  if (snapshot.code === 'desktop_recovery_waiting') return 'desktop_recovery_waiting';
  switch (snapshot.updateOutcome) {
    case 'VERIFYING_AGENT': return 'workspace_update_verifying_agent';
    case 'AGENT_UNVERIFIED': return 'workspace_update_agent_unverified';
    case 'NO_SAVED_CONNECTION': return 'workspace_update_no_saved';
    case 'RECONNECTING': return 'workspace_update_reconnecting';
    case 'WAITING_PERMISSION_LOCAL': return 'input_permission_local';
    case 'WAITING_PERMISSION_PEER': return 'input_permission_peer';
    case 'PERMISSION_EXPIRED': return 'input_permission_retry_help';
    case 'PERMISSION_EXPIRED_PEER': return 'workspace_update_peer_permission_expired';
    case 'RECONNECTED': return 'workspace_update_reconnected';
    case 'OUTCOME_UNKNOWN': return 'workspace_update_unconfirmed';
    case 'NOT_RESUMED': return 'workspace_update_not_resumed';
  }
  if (hasPeer && (snapshot.state === 'CONNECTING' || snapshot.state === 'RECONNECTING')) return 'workspace_peer_waiting';
  return '';
}
