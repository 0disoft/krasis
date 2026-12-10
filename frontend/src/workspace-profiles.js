export const workspaceModes = [
  ['ALL', 'workspace_all_devices'],
  ['HOME', 'device_home'],
  ['STUDY', 'device_study_cafe'],
];

export function workspaceTargets(profiles) {
  if (profiles?.active === 'HOME') return profiles.home;
  if (profiles?.active === 'STUDY') return profiles.study;
  return undefined;
}

export function workspaceInputDefault(snapshot, profiles) {
  if (snapshot.code !== 'ok' || snapshot.state !== 'LOCAL') return undefined;
  const preferred = workspaceTargets(profiles)?.inputPeer;
  return snapshot.peers.find(peer => peer.fingerprint === preferred)?.fingerprint ?? '';
}
