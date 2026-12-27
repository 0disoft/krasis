import { edgeLabels } from './screen-edges.js';
import { clipboardAccessLabel } from './clipboard-bridge.js';

const edges = new Map(Object.entries(edgeLabels));
const transfers = new Set(['WAITING_LINK','RESUMING','EXPIRED','SENDING','ACCEPTED','RECEIVING']);

// Match peerupdate.peerDirectory.workspace. Expire displayed evidence even
// when the next bridge call hangs or the UI was suspended.
const ttl = 6000;
const decisions = new Set(['none','staged','prepared','committed','selection','layout','release','reserved','cancelled','applied','retired','unknown']);
const links = new Set(['LOCAL','CONNECTING','CONNECTED','RECONNECTING','DISCONNECTING','FAULTED','UNKNOWN']);

const groupPhases = new Map([
  ['upgrade_prepared','rd_prepared'], ['upgrade_done','rd_committed'],
  ['rollback_prepared','rd_rollback'], ['reserved','rd_reserved'], ['released','rd_released'],
  ['swap_prepared','rd_swap_wait'], ['swap_released','rd_swap_released'],
  ['swap_committed','rd_swap_done'], ['swap_aborted','rd_swap_abort'],
]);

function groupView(group) {
  if (!group || !/^[0-9a-f]{32}$/.test(group.id) ||
      ![group.floor,group.revision].every(v => typeof v === 'string' && /^[1-9][0-9]{0,19}$/.test(v))) return null;
  return {...group, label:groupPhases.get(group.phase) ?? 'ws_unknown'};
}

function inputLabel(state) {
  switch (state) {
    case 'SEND_RECEIVE': return 'rd_receive';
    case 'SEND_ONLY': return 'rd_send';
    case 'WAITING_PERMISSION': return 'input_permission_waiting';
    case 'PERMISSION_EXPIRED': return 'input_permission_expired';
    default: return 'ws_unknown';
  }
}

export function readinessView(value, now, requested) {
  if (!decisions.has(value?.saved) || !links.has(value.link) ||
      !Number.isSafeInteger(requested) || now < requested || now - requested > ttl) return null;
  const seen = value.lastSeenMillis;
  const valid = Number.isSafeInteger(seen) && seen > 0 && seen <= now && seen <= 8.64e15;
  const fresh = value.online === true && valid && now - seen <= ttl;
  const remote = fresh ? value.peerInput : '';
  const local = value.localInput;
  const action = (state, other) => {
    if (state === 'WAITING_PERMISSION') return 'rd_allow';
    if (state === 'PERMISSION_EXPIRED') return 'input_permission_retry';
    if (other === 'WAITING_PERMISSION' || other === 'PERMISSION_EXPIRED') return 'rd_wait';
    if (!fresh) return 'rd_check';
    if (value.link !== 'CONNECTED') return 'rd_wait';
    if (state === 'SEND_ONLY') return 'rd_review';
    if (other !== 'SEND_ONLY' && other !== 'SEND_RECEIVE') return 'rd_wait';
    return state === 'SEND_RECEIVE' ? 'rd_ok' : 'rd_wait';
  };
  let here = action(local, remote), there = action(remote, local);
  if (['none','staged','retired'].includes(value.saved) && value.link === 'LOCAL' && fresh && here === 'rd_wait' && there === 'rd_wait') here = 'connect';
  if (value.link === 'FAULTED') { here = 'restart'; there = 'rd_wait'; }
  if (value.saved === 'unknown' || value.link === 'UNKNOWN') { here = 'rd_check'; there = 'rd_wait'; }
  if (value.vote === true || ['selection','prepared','layout'].includes(value.saved)) here = there = 'rd_keep';
  switch (value.recovery) {
    case 'permission': here = 'rd_allow'; there = 'rd_wait'; break;
    case 'locked': here = 'rd_unlock'; there = 'rd_wait'; break;
    case 'network': here = 'rd_keep'; there = value.missing === true ? 'rd_check' : 'rd_wait'; break;
  }
  if (value.saved === 'release') { here = 'rd_stop'; there = 'rd_wait'; }
  return {
    group: groupView(value.group),
    saved: 'rd_'+value.saved, vote: value.vote === true, link: value.link,
    edge: value.link === 'CONNECTED' ? edges.get(value.edge) : undefined,
    clipboardLocal: clipboardAccessLabel(value.clipboardLocal),
    clipboardPeer: clipboardAccessLabel(fresh ? value.clipboardPeer : undefined),
    fileLink: transfers.has(value.fileLink) ? 'device_file_'+value.fileLink : undefined,
    local: inputLabel(local), remote: inputLabel(remote),
    missing: value.recovery === 'network' && value.missing === true,
    seen: valid ? seen : 0, fresh, here, there
  };
}
