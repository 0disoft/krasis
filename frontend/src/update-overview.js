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
  if (['FAILED','CANCELLED','NOT_RESUMED','AGENT_UNVERIFIED','OUTCOME_UNKNOWN'].includes(d.phase)) return 'UNCONFIRMED';
  if (['WAITING_DESKTOP','WAITING_PERMISSION_LOCAL','WAITING_PERMISSION_PEER','PERMISSION_EXPIRED','PERMISSION_EXPIRED_PEER'].includes(d.phase)) return 'PERMISSION';
  if (['APPROVAL','INSTALLING','RESTARTING','VERIFYING_AGENT','RECONNECTING','CHECKING','DOWNLOADING'].includes(d.phase)) return d.phase;
  if (d.installed && d.app !== d.installed || agent && agent !== d.app) return 'MISMATCH';
  if (d.phase === 'RECONNECTED') return 'RECONNECTED';
  if (d.phase === 'READY') return 'READY';
  if (d.candidate > d.app) return 'AVAILABLE';
  if (!agent || !d.installed || (d.channel === 'APT' && !d.candidate)) return 'UNKNOWN';
  if (d.candidate && d.app > d.candidate) return 'AHEAD';
  if (d.candidate === agent || d.phase === 'CURRENT') return 'CURRENT';
  return 'UNKNOWN';
}
