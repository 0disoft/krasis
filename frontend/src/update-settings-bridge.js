import { desktopUpdate } from './update-overview.js';
const schema = 'krasis.update-settings/v1';
const codes = new Set(['ok','permission_saved','peer_status_unavailable','busy','cancelled','unavailable','invalid_peer','stale_peer','rejected','outcome_unknown','agent_changed','unsupported']);
const permissions = new Set(['UNKNOWN','ALLOWED','DENIED']);
const states = new Set(['UNKNOWN','ONLINE','STALE']);
const comparisons = new Set(['UNKNOWN','SAME_BUILD','LOCAL_NEWER','PEER_NEWER','DIFFERENT_BUILD','PEER_UNSUPPORTED']);
const validPeer = peer => typeof peer === 'string' && /^[a-f0-9]{64}$/i.test(peer);
const validBuild = build => typeof build === 'string' && (build === '' || build === 'development' || /^(?:[a-f0-9]{40}|[a-f0-9]{64})$/i.test(build));
const validGeneration = n => Number.isInteger(n) && n >= 0 && n <= 1000000;
export const emptyUpdateSettings = (peer = '', code = 'unavailable') => ({schema,code,peer,permission:'UNKNOWN',remotePermission:'UNKNOWN',peerState:'UNKNOWN',appGeneration:0,localGeneration:0,localBuild:'',peerGeneration:0,peerBuild:'',peerUpdateChannel:'',comparison:'UNKNOWN'});

const transferSchema = 'krasis.update-transfer/v1';
export const transferStates = new Set(['IDLE','BUSY','UNAVAILABLE','INVALID_PEER','STALE_PEER','AGENT_CHANGED','AGENT_MISMATCH','REJECTED','PREPARING','QUEUED','SENDING','VERIFYING','DELIVERED','UPDATED','RESTART_UNCONFIRMED','SAME_VERSION','PEER_NEWER','GENERATION_CONFLICT','PEER_BUSY','PEER_UNREACHABLE','PEER_UNSUPPORTED','PEER_NOT_ALLOWED','INVALID_BUNDLE','BUNDLE_MISSING','HASH_MISMATCH','STORAGE_FAILED','TRANSFER_INTERRUPTED','PEER_APPLY_FAILED','EXPIRED','PEER_REJECTED','TRANSFER_UNKNOWN']);
export const emptyUpdateTransfer = (peer = '', state = 'IDLE') => ({schema:transferSchema,peer,state,id:'',bytes:0,total:0,generation:0,build:''});
export const transferActive = state => ['PREPARING','QUEUED','SENDING','VERIFYING','DELIVERED'].includes(state);

function workspaceRuntime(value) {
  if (['IDLE','LEGACY','V1','TRANSITION'].includes(value?.mode) &&
      ['OFF','TEST','OPT_IN','VERIFIED'].includes(value.ring)) return { mode:value.mode, ring:value.ring };
}

export function createUpdateSettingsBridge(binding) {
  let busy = false;
  async function transfer(method,peer) {
    const fallback = state => emptyUpdateTransfer(peer,state);
    if (!validPeer(peer)) return fallback('INVALID_PEER');
    if (busy) return fallback('BUSY');
    busy = true;
    try {
      const v = await binding[method](peer);
      if (!v || v.schema !== transferSchema || v.peer !== peer || !transferStates.has(v.state) ||
          typeof v.id !== 'string' || (v.id !== '' && !/^[a-f0-9]{32}$/i.test(v.id)) ||
          !Number.isSafeInteger(v.bytes) || !Number.isSafeInteger(v.total) || v.bytes < 0 || v.total < 0 || v.bytes > v.total || v.total > 96*1024*1024 ||
          !validGeneration(v.generation) || !validBuild(v.build)) return fallback('TRANSFER_UNKNOWN');
      return Object.fromEntries(Object.keys(emptyUpdateTransfer()).map(key => [key,v[key]]));
    } catch { return fallback(method === 'SendUpdate' ? 'TRANSFER_UNKNOWN' : 'UNAVAILABLE'); }
    finally { busy = false; }
  }
  async function call(method, peer, ...args) {
    if (!validPeer(peer)) return emptyUpdateSettings('', 'invalid_peer');
    if (busy) return emptyUpdateSettings(peer, 'busy');
    busy = true;
    try {
      const v = await binding[method](peer, ...args);
      if (!v || v.schema !== schema || v.peer !== peer || !codes.has(v.code) ||
          !permissions.has(v.permission) || !permissions.has(v.remotePermission) ||
          !states.has(v.peerState) || !comparisons.has(v.comparison) ||
          !validGeneration(v.appGeneration) || !validGeneration(v.localGeneration) || !validGeneration(v.peerGeneration) ||
          !validBuild(v.localBuild) || !validBuild(v.peerBuild)) return emptyUpdateSettings(peer);
      const result = Object.fromEntries(Object.keys(emptyUpdateSettings()).map(key => [key, v[key]]));
      result.peerUpdateChannel = result.peerState === 'ONLINE' && v.peerUpdateChannel === 'APT' ? 'APT' : '';
      const here = workspaceRuntime(v.localWorkspace), there = workspaceRuntime(v.peerWorkspace);
      if (here && result.localGeneration) result.localWorkspace = here;
      if (there && result.peerState === 'ONLINE' && result.peerGeneration) result.peerWorkspace = there;
      if (v.evidence) {
        const {localAt,peerAt,localReconnected,peerReconnected} = v.evidence;
        result.evidence = {localAt,peerAt,localReconnected:localReconnected === true,peerReconnected:peerReconnected === true};
      }
      const local = desktopUpdate(v.localDesktop);
      const remote = desktopUpdate(v.peerDesktop);
      if (local && local.app === result.appGeneration) {
        result.localDesktop = local;
        if (['FILES','INPUT','PEER'].includes(v.hold)) result.hold = v.hold;
      }
      if (remote && result.peerState === 'ONLINE' && result.peerGeneration >= 623) result.peerDesktop = remote;
      if (result.peerState !== 'ONLINE') {
        result.peerGeneration = 0; result.peerBuild = ''; result.remotePermission = 'UNKNOWN'; result.comparison = 'UNKNOWN';
      }
      return result;
    } catch { return emptyUpdateSettings(peer, method === 'UpdatePermission' ? 'outcome_unknown' : 'unavailable'); }
    finally { busy = false; }
  }
  // Device details and the update dialog can inspect the same peer.
  // Share only an outstanding read. Permission writes keep their existing gate.
  let inspection;
  function status(peer) {
    if (inspection && inspection.peer === peer) return inspection.pending;
    if (busy || !validPeer(peer)) return call('UpdateSettings', peer);
    const pending = call('UpdateSettings', peer).finally(() => { inspection = undefined; });
    inspection = { peer, pending };
    return pending;
  }
  return Object.freeze({
    transfer: peer => transfer('UpdateTransfer',peer),
    send: peer => transfer('SendUpdate',peer),
    status,
    permit: (peer, allow) => typeof allow === 'boolean' ? call('UpdatePermission', peer, allow) : Promise.resolve(emptyUpdateSettings('', 'invalid_peer')),
  });
}
