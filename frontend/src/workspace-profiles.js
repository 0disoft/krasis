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

// Only authenticated management observations count. Never choose on a tie.
export function recommendWorkspace(profiles, peers) {
  const online = new Set(peers.filter(p => p.online === true).map(p => p.fingerprint));
  let best = 0, winner = '';
  for (const [id, space] of Object.entries(profiles?.spaces ?? {})) {
    const count = Object.keys(space.members).filter(fp => online.has(fp)).length;
    if (count > best) { best = count; winner = id; }
    else if (count === best) winner = '';
  }
  return winner === profiles?.active ? '' : winner;
}
