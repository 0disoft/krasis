import { parseEdgeProfile } from './edge-overlap.js';
import { validUpdatePhase } from './update-progress.js';
import { readInputSwitchStatus } from './input-switch-status.js';

const updateOutcomes = new Set([
  'VERIFYING_AGENT', 'AGENT_UNVERIFIED', 'NO_SAVED_CONNECTION', 'RECONNECTING', 'RECONNECTED',
  'WAITING_PERMISSION_LOCAL', 'WAITING_PERMISSION_PEER', 'PERMISSION_EXPIRED', 'PERMISSION_EXPIRED_PEER', 'OUTCOME_UNKNOWN', 'NOT_RESUMED',
]);
const states = new Set(['LOCAL', 'CONNECTING', 'CONNECTED', 'RECONNECTING', 'DISCONNECTING', 'FAULTED', 'UNKNOWN']);
const inputSetupStates = new Set(['NOT_INSTALLED','UPDATE_REQUIRED','READY','UPDATING','CANCELLED','FAILED','PENDING','UNKNOWN','SERVICE_STOPPED','SERVICE_RECOVERY_REQUIRED']);
const refreshCodes = new Set(['ok','input_refresh_cancelled','input_refresh_pending','input_refresh_failed','busy']);
const reconnectCodes = new Set(['not_attempted','ok','unavailable','outcome_unknown','cancelled','stale_peer','invalid_peer','rejected','recovery_required','agent_incompatible','busy','input_refresh_wait_expired','input_refresh_restore_failed']);
const inputStates = new Set(['WAITING_PERMISSION', 'SEND_ONLY', 'SEND_RECEIVE']);
const peerInputStates = new Set([...inputStates, 'PERMISSION_EXPIRED']);
const platforms = new Set(['ubuntu', 'linux', 'windows']);

// Only a native-owned binding is accepted. This module never discovers endpoint
// files, makes HTTP calls, stores tokens, or silently falls back to mock success.
export function createBridge(binding) {
  if (!binding || ['Refresh', 'Connect', 'Disconnect'].some(name => typeof binding[name] !== 'function')) {
    throw new Error('bridge_unavailable');
  }
  let busy = false;
  let refreshing = false;
  let latest;
  const copy = value => ({ ...value, peers: value.peers.map(peer => ({ ...peer })),
    ...(value.inputSwitch ? { inputSwitch: { ...value.inputSwitch } } : {}) });
  async function call(method, args = [], readOnly = false) {
    if (readOnly ? refreshing : busy) throw new Error('bridge_busy');
    if (readOnly) refreshing = true;
    else busy = true;
    try {
      const value = await binding[method](...args);
      if (!value || value.schema !== 'krasis.desktop/v1' || !states.has(value.state) ||
          !Array.isArray(value.peers) || typeof value.code !== 'string' ||
          (value.activeFingerprint !== undefined && (typeof value.activeFingerprint !== 'string' ||
            !/^[a-f0-9]{64}$/i.test(value.activeFingerprint))) ||
          typeof value.peerAlias !== 'string' || typeof value.notice !== 'string' ||
          (value.revision !== undefined && (!Number.isSafeInteger(value.revision) || value.revision < 0)) ||
          value.peers.some(p => !p || typeof p.alias !== 'string' || !p.alias ||
            typeof p.fingerprint !== 'string' || !/^[a-f0-9]{64}$/i.test(p.fingerprint))) {
        throw new Error('bridge_protocol');
      }
      if (latest && value.revision > 0 && value.revision < latest.revision) return copy(latest);
      const inputSwitch = readInputSwitchStatus(value.inputSwitch);
      const result = { schema: value.schema, state: value.state, peerAlias: value.peerAlias,
        ...(value.activeFingerprint ? {activeFingerprint:value.activeFingerprint} : {}),
        ...(value.state === 'RECONNECTING' && value.linkDown === true ? {linkDown:true} : {}),
        ...(value.state === 'RECONNECTING' && ['address_listener_bind_failed','address_listener_rebound','address_advertisement_unavailable','address_save_failed','address_discovery_unavailable','address_discovery_exhausted'].includes(value.listenerStage) ? {listenerStage:value.listenerStage} : {}),
        code: value.code, notice: value.notice,
        updateStage: ['INSTALLING','RESTARTING','WAITING_SAFE_APPLY','WAITING_SAFE_RESTART'].includes(value.updateStage) ? value.updateStage : '',
        updateOutcome: updateOutcomes.has(value.updateOutcome) ? value.updateOutcome : '',
        ...(validUpdatePhase(value.updatePhase) ? { updatePhase: value.updatePhase } : {}),
        ...(inputSwitch ? { inputSwitch } : {}),
		inputPermissionExpired: value.state === 'LOCAL' && value.stopReason === 'input_permission_expired',
        inputSwitchTimedOut: value.state === 'LOCAL' && value.stopReason === 'input_switch_timeout',
		resumeState: ['SAVED','FAILED'].includes(value.resumeState) ? value.resumeState : 'UNKNOWN',
		inputRefreshCode: value.inputRefreshCode === undefined ? '' : refreshCodes.has(value.inputRefreshCode) ? value.inputRefreshCode : 'unknown',
		inputAttemptCode: value.inputAttemptCode === undefined ? '' : refreshCodes.has(value.inputAttemptCode) ? value.inputAttemptCode : 'unknown',
		reconnectCode: value.reconnectCode === undefined ? '' : reconnectCodes.has(value.reconnectCode) ? value.reconnectCode : 'unknown',
        capturePhase: value.state === 'CONNECTED' && ['DELAYED','INPUT_RECOVERY','MOTION_PAUSED','CLICK_CANCELED'].includes(value.capturePhase) ? value.capturePhase : '',
        boundaryBlocked: value.state === 'CONNECTED' && ['LOCAL_MENU','MOUSE_CAPTURE','PRESSED_INPUT','MOVE_SIZE'].includes(value.boundaryBlocked) ? value.boundaryBlocked : '',
		inputBackend: ['PROTECTED','PORTABLE'].includes(value.inputBackend) ? value.inputBackend : 'UNKNOWN',
        inputSetup: inputSetupStates.has(value.inputSetup) ? value.inputSetup : 'UNKNOWN',
        ...(inputStates.has(value.inputState) ? { inputState: value.inputState } : {}),
        ...(value.revision > 0 ? { revision: value.revision } : {}),
        peers: value.peers.map(p => ({ alias: p.alias, fingerprint: p.fingerprint,
          ...(p.allowInboundControl === true ? { allowInboundControl: true } : {}),
          ...(peerInputStates.has(p.inputState) ? { inputState: p.inputState } : {}),
          ...(platforms.has(p.platform) ? { platform: p.platform } : {}),
          ...(p.layout === 'HORIZONTAL' ? { layout: p.layout } : {}),
          ...(p.verticalLayout === true ? { verticalLayout: true } : {}),
          ...(p.overlapAvailable === true ? { overlapAvailable:true } : {}),
          ...(p.overlapAvailable === true && parseEdgeProfile(p.edgeProfile) ? { edgeProfile:p.edgeProfile } : {}),
          ...(p.verticalLayout === true && ['HORIZONTAL','TOP','BOTTOM'].includes(p.placement) ? { placement: p.placement } : {}),
          ...(p.imageClipboard === true ? { imageClipboard: true } : {}),
          ...(p.deviceFiles === true ? { deviceFiles: true } : {}),
          ...(value.state === 'CONNECTED' && p.inputConnected === true ? { inputConnected: true } : {}),
          ...(p.online === true ? { online: true } : {}),
          ...(Number.isSafeInteger(p.lastSeenMillis) && p.lastSeenMillis > 0 && p.lastSeenMillis <= 8.64e15 ? { lastSeenMillis: p.lastSeenMillis } : {}),
          ...(['APT','APP'].includes(p.releaseUpdates) ? { releaseUpdates: p.releaseUpdates } : {}),
          ...(p.clipboardReady === true ? { clipboardReady: true } : {}),
          ...(p.peerUpdateAllowed === true ? { peerUpdateAllowed: true } : {}) })) };
      if (result.revision > 0) latest = copy(result);
      return result;
    } catch (error) {
      // Native errors can contain transport details. Keep those out of the UI.
      if (error?.message === 'bridge_protocol') throw error;
      throw new Error('bridge_failed');
    } finally {
      if (readOnly) refreshing = false;
      else busy = false;
    }
  }
  function select(method, peer) {
    if (!peer || typeof peer.alias !== 'string' || !peer.alias || peer.alias.length > 256 ||
        typeof peer.fingerprint !== 'string' || !/^[a-f0-9]{64}$/i.test(peer.fingerprint)) {
      return Promise.reject(new Error('bridge_invalid_peer'));
    }
    return call(method, [peer.alias, peer.fingerprint]);
  }
  // Only cached Refresh has an independent read lane. Fresh health checks and
  // all explicit actions still share one mutation lane without automatic replay.
  return Object.freeze({
    refresh: () => call('Refresh', [], true),
    refreshNow: () => call('RefreshNow'),
    connect: peer => select('Connect', peer),
    switchInput: peer => select('SwitchInput', peer),
    disconnect: () => call('Disconnect'),
    restart: () => call('Restart'),
    inputRefresh: () => call('InputRefresh'),
  });
}
