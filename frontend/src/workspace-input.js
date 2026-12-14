import { workspaceUpdateNotice, workspaceUpdatePhase } from './update-progress.js';
import { inputSwitchNotice } from './input-switch-status.js';

const readyStates = new Set(['SEND_ONLY', 'SEND_RECEIVE']);
const opposite = { LEFT: 'RIGHT', RIGHT: 'LEFT', TOP: 'BOTTOM', BOTTOM: 'TOP' };
const indicators = { LEFT:'left', RIGHT:'right', TOP:'up', BOTTOM:'down' };
const platformNames = { ubuntu: 'Ubuntu', linux: 'Linux', windows: 'Windows' };

export function workspaceDisplaySnapshot(snapshot, selectedPeer) {
  // A finished switch stays in the agent's history after the selection changes.
  const last = snapshot.inputSwitch;
  if (snapshot.state !== 'LOCAL' || last?.phase !== 'LOCAL' ||
      !selectedPeer?.fingerprint || selectedPeer.fingerprint === last.target) return snapshot;
  const prompt = selectedPeer.inputState === 'WAITING_PERMISSION' ||
    (selectedPeer.inputState === 'PERMISSION_EXPIRED' && ['ubuntu', 'linux'].includes(selectedPeer.platform));
  return prompt ? { ...snapshot, inputSwitch: undefined } : snapshot;
}

export function workspaceInputDisplay(snapshot, selectedPeer, edge) {
  const local = snapshot.inputState;
  const peer = selectedPeer?.inputState;
  const platform = platformNames[selectedPeer?.platform] ?? '';
  const switching = snapshot.inputSwitch?.phase;
  if (switching && switching !== 'CONNECTED') {
    if (switching === 'WAITING_LOCAL_PERMISSION') return { permission: 'local', indicator: 'waiting', platform };
    if (switching === 'WAITING_PEER_PERMISSION') return { permission: 'peer', indicator: 'waiting', platform };
    if (switching === 'PEER_PERMISSION_EXPIRED') return { permission: 'peer-expired', platform };
    return { platform };
  }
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
  const phase = workspaceUpdatePhase(snapshot);
  if (['INSTALLING', 'RESTARTING'].includes(phase)) return 'workspace_updating';
  if (['WAITING_PERMISSION_LOCAL', 'WAITING_PERMISSION_PEER'].includes(phase)) return 'input_permission_waiting';
  if (['PERMISSION_EXPIRED', 'PERMISSION_EXPIRED_PEER'].includes(phase)) return 'input_permission_expired';
  if (['RELEASING', 'STOPPING'].includes(snapshot.inputSwitch?.phase)) return 'input_switch_releasing';
  return snapshot.state;
}

export function workspaceConnectionNotice(snapshot, input, canRetryPermission, hasPeer) {
  const switchNotice = inputSwitchNotice(snapshot.inputSwitch);
  if (switchNotice) return switchNotice;
  if (input.permission === 'local') return 'input_permission_local';
  if (canRetryPermission) return 'input_permission_retry_help';
  if (input.permission === 'peer-expired') return 'input_permission_peer_retry_help';
  if (input.permission === 'peer') return 'input_permission_peer';
  if (snapshot.inputSwitchTimedOut) return 'input_switch_timeout';
  const updateNotice = workspaceUpdateNotice(snapshot);
  if (updateNotice) return updateNotice;
  if (snapshot.state === 'RECONNECTING') {
    if (snapshot.linkDown) return 'workspace_network_wait';
    if (snapshot.listenerStage) return snapshot.listenerStage;
    if (snapshot.peerAlias) return 'workspace_reconnecting';
    if (hasPeer) return 'workspace_peer_waiting';
  }
  if (hasPeer && snapshot.state === 'CONNECTING') return 'workspace_peer_waiting';
  return '';
}
