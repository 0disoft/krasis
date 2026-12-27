import { validUpdatePhase } from './update-progress.js';

const generation = n => Number.isInteger(n) && n >= 0 && n <= 1000000;
const waiting = phase => ['WAITING_SAFE_APPLY','WAITING_SAFE_RESTART'].includes(phase);

export function desktopUpdate(value) {
  if (!value || !generation(value.app) || value.app < 623 ||
      !generation(value.installed ?? 0) || !generation(value.candidate ?? 0) ||
      !['APT','PREVIEW','RELEASE','MANUAL'].includes(value.channel) ||
      !(validUpdatePhase(value.phase) || ['APPROVAL','IDLE','CURRENT','AVAILABLE','READY'].includes(value.phase))) return null;
  return { app:value.app, installed:value.installed ?? 0, candidate:value.candidate ?? 0,
    channel:value.channel, phase:value.phase };
}

export function updateState(d, agent, hold) {
  if (!d) return 'UNKNOWN';
  if (waiting(d.phase)) return ['INPUT','FILES','PEER'].includes(hold) ? hold : 'WAITING';
  if (['NO_SAVED_CONNECTION','FAILED','CANCELLED','NOT_RESUMED','AGENT_UNVERIFIED','OUTCOME_UNKNOWN'].includes(d.phase)) return 'UNCONFIRMED';
  if (['WAITING_DESKTOP','WAITING_PERMISSION_LOCAL','WAITING_PERMISSION_PEER','PERMISSION_EXPIRED','PERMISSION_EXPIRED_PEER'].includes(d.phase)) return 'PERMISSION';
  if (['APPROVAL','INSTALLING','RESTARTING','VERIFYING_AGENT','RECONNECTING','CHECKING','DOWNLOADING'].includes(d.phase)) return d.phase;
  if (d.installed && d.app !== d.installed || agent && agent !== d.app) return 'MISMATCH';
  if (d.phase === 'READY') return 'READY';
  if (d.candidate > d.app) return 'AVAILABLE';
  if (!agent || !d.installed || !d.candidate) return 'UNKNOWN';
  return d.app > d.candidate ? 'AHEAD' : 'CURRENT';
}

// Compare each machine with its own channel. The agent timestamps both
// observations on this machine, so no clock synchronization is required.
export function updateOverview(current, activeFingerprint, now, sessionFingerprint = activeFingerprint) {
  const e = current.evidence;
  const connected = current.code === 'ok' && current.peerState === 'ONLINE' &&
    !!activeFingerprint && activeFingerprint === current.peer;
  function device(remote) {
    const agent = remote ? current.peerGeneration : current.localGeneration;
    const at = remote ? e?.peerAt : e?.localAt;
    const fresh = Number.isSafeInteger(at) && at > 0 && at <= now && now-at <= (remote ? 6000 : 15000);
    const report = (e && !fresh) || (remote && current.peerState !== 'ONLINE') ? null :
      remote ? current.peerDesktop : current.localDesktop;
    const recovered = remote ? e?.peerReconnected : e?.localReconnected;
    let state = updateState(report,agent,remote ? '' : current.hold);
    const complete = connected && fresh && !!report && recovered === true && agent >= 686 &&
      report.installed === agent && report.app === agent && report.candidate === agent &&
      ['CURRENT','IDLE','RECONNECTED'].includes(report.phase);
    if (complete) state = 'RECONNECTED';
    let action = '';
    const windows = ['PREVIEW','RELEASE'].includes(report?.channel);
    if (windows && ['CANCELLED','FAILED','READY','INSTALLING'].includes(report.phase)) action = 'windows';
    else if (report?.channel === 'APT' && (state === 'AVAILABLE' || ['APPROVAL','FAILED','CANCELLED'].includes(report.phase))) action = 'apt';
    else if (state === 'FILES') action = 'files';
    else if (state === 'INPUT') action = 'idle';
    else if (['WAITING','PEER'].includes(state)) action = 'wait';
    else if (['UNKNOWN','UNCONFIRMED','AVAILABLE'].includes(state)) action = 'check';
    return { report, agent, state, complete, action, at:fresh && report ? at : 0 };
  }
  const local = device(false), peer = device(true);
  // Permission phases are relative to the reporting PC. Translate them
  // once so the instruction is shown under the PC that needs approval.
  for (const [source, other] of [[local,peer],[peer,local]]) {
    const phase = source.report?.phase;
    if (source.state !== 'PERMISSION' || phase === 'WAITING_DESKTOP') continue;
    // A report may refer to a third computer. Never name the selected
    // device as the other end of an unrelated session.
    if (phase.endsWith('_PEER') && (!sessionFingerprint || sessionFingerprint !== current.peer)) continue;
    const target = phase.endsWith('_PEER') ? other : source;
    const expired = phase.startsWith('PERMISSION_EXPIRED');
    if (!target.permission || expired) target.permission = expired ? 'expired' : 'allow';
  }
  return {local, peer, complete:local.complete && peer.complete};
}
