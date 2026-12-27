import { workspaceIdentity } from './workspace-poll.js';

// Only an acknowledged desktop switch can arm a single return attempt.
export function beginReturn(snapshot, target) {
  const owner = workspaceIdentity(snapshot).active;
  if (snapshot.state !== 'CONNECTED' || !owner?.inputConnected ||
      owner.fingerprint === target || !target) return null;
  return {from:owner.fingerprint, alias:owner.alias, target};
}

export function observeReturn(plan, snapshot) {
  if (!plan || snapshot.code !== 'ok') return {};
  const previous = snapshot.peers.find(p => p.fingerprint === plan.from && p.alias === plan.alias);
  if (!previous) return {};
  const status = snapshot.inputSwitch;
  if (status && status.target !== plan.target) return {};
  if (snapshot.state === 'CONNECTED') {
    const owner = workspaceIdentity(snapshot).active;
    return owner?.inputConnected && owner.fingerprint === plan.target
      ? {back:plan.from} : {};
  }
  if (snapshot.state === 'LOCAL') {
    if (previous.online && !previous.inputConnected && status?.phase === 'LOCAL' &&
        ['connection_timeout','connection_unavailable'].includes(status.reason)) {
      return {restore:previous};
    }
    return {};
  }
  if (status && ['CONNECTING','RECONNECTING','DISCONNECTING'].includes(snapshot.state) &&
      !['PEER_PERMISSION_EXPIRED','RECOVERY_REQUIRED'].includes(status.phase) &&
      (!status.reason || ['connection_timeout','connection_unavailable'].includes(status.reason))) return {pending:plan};
  return {};
}

// After a boundary crossing the toolbar may still show the original peer.
// Keep the way back visible and address each action by fingerprint.
export function destinationCards(peers, selected, back) {
  const owner = peers.find(p => p.inputConnected)?.fingerprint ?? selected;
  const rank = p => p.online ? (p.fingerprint === back ? 2 : 1) : 0;
  return peers.filter(p => !p.inputConnected && p.fingerprint !== owner)
    .sort((a,b) => rank(b) - rank(a));
}
