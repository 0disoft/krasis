export const workspaceModes = [
  ['ALL', 'workspace_all_devices'],
  ['HOME', 'workspace_legacy_one'],
  ['STUDY', 'workspace_legacy_two'],
];

// Older clients require both reserved slots on disk. Only show configured slots.
export function visibleWorkspaceIds(profiles) {
  return ['ALL', ...Object.entries(profiles?.spaces ?? {})
    .filter(([id, space]) => id === profiles.active || space.name ||
      Object.keys(space.members).length || space.targets.inputPeer || space.targets.filePeer)
    .map(([id]) => id)];
}

export function workspaceTargets(profiles) {
  if (profiles?.spaces) return profiles.spaces[profiles.active]?.targets;
  if (profiles?.active === 'HOME') return profiles.home;
  if (profiles?.active === 'STUDY') return profiles.study;
  return undefined;
}

export function workspaceInputDefault(snapshot, profiles) {
  if (snapshot.code !== 'ok' || snapshot.state !== 'LOCAL') return undefined;
  const preferred = workspaceTargets(profiles)?.inputPeer;
  return snapshot.peers.find(peer => peer.fingerprint === preferred)?.fingerprint ?? '';
}

export function workspaceName(profiles, mode, t) {
  const key = workspaceModes.find(([id]) => id === mode)?.[1];
  return profiles?.spaces?.[mode]?.name || (key ? t(key) : '');
}

export function deviceName(peer, profiles) {
  const label = profiles?.spaces?.[profiles.active]?.members?.[peer.fingerprint];
  return label && label !== peer.alias ? label + ' · ' + peer.alias : peer.alias;
}

// Only fresh authenticated peers qualify. An explicit recent choice on the
// same display can resolve a tie, but never outranks more online members.
export function recommendWorkspace(profiles, peers, preferred = '') {
  const online = new Set(peers.filter(p => p.online === true).map(p => p.fingerprint));
  let best = 0, winners = [];
  for (const [id, space] of Object.entries(profiles?.spaces ?? {})) {
    const count = Object.keys(space.members).filter(fp => online.has(fp)).length;
    if (!count || count < best) continue;
    if (count > best) { winners = []; best = count; }
    winners.push(id);
  }
  if (winners.includes(profiles?.active)) return '';
  if (winners.length === 1) return winners[0];
  return winners.includes(preferred) ? preferred : '';
}

// Store no aliases, network addresses, clipboard contents or peer identifiers.
const contextKey = 'krasis.workspace.recommendations.v1';
export function displayContext() {
  return [screen.width,screen.height,window.devicePixelRatio].join('/');
}
export function recommendationMemory(display, now = Date.now(), storage) {
  try {
    const data = JSON.parse((storage ?? localStorage).getItem(contextKey) || '[]');
    if (!Array.isArray(data)) return [];
    return data.slice(0,8).filter(v => v && typeof v.id === 'string' && v.id.length <= 32 &&
      v.display === display && Number.isSafeInteger(v.at) && now >= v.at &&
      now - v.at < (v.dismissed ? 86400000 : 30 * 86400000));
  } catch { return []; }
}
export function rememberWorkspace(display, id, dismissed, now = Date.now(), storage) {
  if (!id || id === 'ALL') return;
  try {
    const store = storage ?? localStorage;
    const data = JSON.parse(store.getItem(contextKey) || '[]');
    const others = (Array.isArray(data) ? data : []).filter(v => v && !(v.display === display && v.id === id));
    store.setItem(contextKey, JSON.stringify([{id,display,dismissed,at:now},...others].slice(0,8)));
  } catch { /* Suggestions still work without persistence. */ }
}
export function contextualWorkspace(profiles, peers, history) {
  const recent = history.find(v => !v.dismissed && profiles?.spaces?.[v.id]);
  const winner = recommendWorkspace(profiles,peers,recent?.id);
  return history.some(v => v.dismissed && v.id === winner) ? '' : winner;
}
