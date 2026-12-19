// Only an acknowledged desktop switch can arm a single return attempt.
export function beginReturn(snapshot, target) {
  const owner = snapshot.peers.find(p => p.inputConnected);
  if (snapshot.state !== 'CONNECTED' || !owner || owner.alias !== snapshot.peerAlias ||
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
    return snapshot.peers.some(p => p.fingerprint === plan.target && p.inputConnected)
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
