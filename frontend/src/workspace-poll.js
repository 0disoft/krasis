// Resolve against one observation. Never reassign an unknown fingerprint
// to a new registration that happens to have the same name.
export function workspaceIdentity(snapshot) {
  const {state, peers, peerAlias, activeFingerprint} = snapshot;
  const permission = state === 'LOCAL' && snapshot.inputPermissionExpired;
  const session = ['CONNECTING','CONNECTED','RECONNECTING','DISCONNECTING'].includes(state);
  if (!session && !permission) return {blocked:false};
  const matches = peers.filter(p => activeFingerprint
    ? p.fingerprint.toLowerCase() === activeFingerprint.toLowerCase()
    : peerAlias && p.alias === peerAlias);
  const peer = matches[0];
  if (matches.length !== 1 || peers.some(p => p !== peer &&
      (p.inputConnected || (peerAlias && p.alias === peerAlias) ||
       p.fingerprint.toLowerCase() === peer.fingerprint.toLowerCase()))) return {blocked:true};
  return permission ? {permission:peer, blocked:false} : {active:peer, blocked:false};
}

export function workspacePeerSelection(snapshot, selected, identity = workspaceIdentity(snapshot)) {
  if (identity.blocked) return '';
  if (identity.active) return identity.active.fingerprint;
  if (snapshot.peers.some(peer => peer.fingerprint === selected)) return selected;
  return (identity.permission ?? snapshot.peers[0])?.fingerprint ?? '';
}

// Cached workspace reads never occupy the mutation queue. An action invalidates
// both successful and failed reads started before it, including unversioned errors.
export function createWorkspacePoll({ read, ready, apply, failed }) {
  let pending = false, epoch = 0, rerun = false;
  const poll = Object.freeze({
    invalidate() { ++epoch; },
    async refresh(changed = false) {
      if (pending) {
        if (changed) { ++epoch; rerun = true; }
        return;
      }
      if (!ready()) return;
      const started = epoch;
      pending = true;
      try {
        const value = await read();
        if (started === epoch && ready()) apply(value);
      } catch {
        if (started === epoch && ready()) failed();
      } finally {
        pending = false;
        if (rerun) { rerun = false; await poll.refresh(); }
      }
    },
  });
  return poll;
}

// Each lane retains its own action gate. A failed lane must not stop unrelated
// reads or break the next polling cycle; the caller waits for all lanes to settle.
export function pollStatus(tasks) {
  return Promise.allSettled(tasks.map(async task => task()));
}

// Each feature has one outstanding read at most. A slow or failed auxiliary
// bridge must not delay the next connection snapshot or create a retry storm.
export function createPollLanes(now = () => performance.now()) {
  const lanes = new Map();
  return (key, interval, task, force = false) => {
    const lane = lanes.get(key) ?? { pending: false, last: -Infinity };
    const start = now();
    if (lane.pending || (!force && start - lane.last < interval)) return;
    lanes.set(key, lane);
    lane.pending = true;
    lane.last = start;
    return pollStatus([task]).finally(() => { lane.pending = false; });
  };
}

export function workspaceCadence(state, switching, focused, notifications = false) {
  const changing = switching || ['CONNECTING','RECONNECTING','DISCONNECTING'].includes(state);
  const idle = !focused && !changing;
  return {idle, connection: changing ? 250 : idle ? (notifications ? 10000 : 4000) : 1500, tick: changing ? 250 : idle ? 1000 : 500};
}

// Only defer secondary reads in a hidden, settled workspace. Keep the
// connection clock, switching progress and active operations independent.
export function auxiliaryCadence({idle, hidden, filesOpen, shelfOpen, replacing, copying}) {
  const quiet = idle && hidden;
  return {
    layout: quiet ? 24000 : idle ? 8000 : 3000,
    clipboard: copying ? 1500 : quiet ? 15000 : idle ? 5000 : 1500,
    offers: shelfOpen ? 1500 : quiet ? 15000 : idle ? 5000 : 1500,
    files: filesOpen ? 1500 : quiet ? 15000 : 4000,
    replacement: replacing ? 1500 : quiet ? 15000 : idle ? 5000 : 1500,
  };
}
