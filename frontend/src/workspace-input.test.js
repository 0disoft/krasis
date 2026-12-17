import assert from 'node:assert/strict';
import test from 'node:test';
import { workspaceUpdateNotice } from './update-progress.js';
import { workspaceConnectionBadge, workspaceConnectionNotice, workspaceInputDisplay, workspacePlacementNotice } from './workspace-input.js';

const ready = inputState => ({ state: 'CONNECTED', inputState });
const ubuntu = inputState => ({ platform: 'ubuntu', inputState });

test('shows physical input direction consistently from both sides', () => {
  assert.equal(workspaceInputDisplay(ready('SEND_ONLY'), { inputState: 'SEND_RECEIVE' }, 'RIGHT').indicator, 'right');
  assert.equal(workspaceInputDisplay(ready('SEND_RECEIVE'), ubuntu('SEND_ONLY'), 'LEFT').indicator, 'right');
  assert.equal(workspaceInputDisplay(ready('SEND_ONLY'), { inputState: 'SEND_RECEIVE' }, 'LEFT').indicator, 'left');
  assert.equal(workspaceInputDisplay(ready('SEND_RECEIVE'), ubuntu('SEND_RECEIVE'), 'LEFT').indicator, 'both');
  assert.equal(workspaceInputDisplay(ready('SEND_ONLY'), ubuntu('SEND_ONLY'), 'LEFT').indicator, 'disabled');
  assert.equal(workspaceInputDisplay(ready('SEND_RECEIVE'), ubuntu('SEND_ONLY'), null).indicator, 'unknown');
  assert.equal(workspaceInputDisplay(ready('SEND_RECEIVE'), {}, 'LEFT').indicator, 'unknown');
});

test('shows who can approve, without treating a generic connection wait as a prompt', () => {
  const connecting = { state: 'CONNECTING' };
  const requesting = { ...connecting, inputState: 'WAITING_PERMISSION' };
  assert.equal(workspaceInputDisplay(requesting, {}, 'RIGHT').permission, 'local');
  assert.equal(workspaceInputDisplay(connecting, {}, 'RIGHT').permission, undefined);
  assert.deepEqual(workspaceInputDisplay({ state: 'LOCAL' }, ubuntu('WAITING_PERMISSION'), 'LEFT'), {
    permission: 'peer', indicator: 'waiting', platform: 'Ubuntu',
  });
  assert.equal(workspaceInputDisplay(ready('SEND_RECEIVE'), ubuntu('WAITING_PERMISSION'), 'LEFT').permission, undefined);
  assert.equal(workspaceInputDisplay({ ...requesting, state: 'DISCONNECTING' }, ubuntu('WAITING_PERMISSION'), 'LEFT').permission, undefined);
});

test('distinguishes local installation, peer wait, and which PC needs approval', () => {
  const waiting = { state: 'RECONNECTING' };
  assert.equal(workspaceConnectionNotice({ ...waiting, updateStage: 'INSTALLING' }, {}, false, true), 'workspace_update_installing');
  assert.equal(workspaceConnectionNotice({ ...waiting, updateStage: 'RESTARTING' }, {}, false, true), 'workspace_update_restarting');
  assert.equal(workspaceConnectionNotice(waiting, {}, false, true), 'workspace_peer_waiting');
  assert.equal(workspaceConnectionNotice(waiting, { permission: 'peer' }, false, true), 'input_permission_peer');
  assert.equal(workspaceConnectionNotice(waiting, { permission: 'local' }, false, true), 'input_permission_local');
  assert.equal(workspaceConnectionNotice({ state: 'LOCAL' }, {}, true, true), 'input_permission_retry_help');
  assert.equal(workspaceConnectionNotice({ state: 'CONNECTED' }, {}, false, true), '');
});

test('keeps the local permission timeout visible over a replacement notice', () => {
  const expired = { state: 'LOCAL', updateStage: 'RESTARTING' };
  assert.equal(workspaceConnectionBadge(expired, {}, true), 'input_permission_expired');
  assert.equal(workspaceConnectionNotice(expired, {}, true, true), 'input_permission_retry_help');
  assert.equal(workspaceConnectionBadge(expired, {}, false), 'workspace_updating');
  assert.equal(workspaceConnectionNotice(expired, {}, false, true), 'workspace_update_restarting');
});

test('an observed permission prompt takes precedence over the update notice', () => {
  const restarting = { state: 'CONNECTING', updateStage: 'RESTARTING' };
  assert.equal(workspaceConnectionBadge(restarting, { permission: 'local' }, false), 'input_permission_waiting');
  assert.equal(workspaceConnectionNotice(restarting, { permission: 'local' }, false, true), 'input_permission_local');
  assert.equal(workspaceConnectionNotice(restarting, { permission: 'peer' }, false, true), 'input_permission_peer');
  assert.equal(workspaceConnectionNotice(restarting, {}, false, true), 'workspace_update_restarting');
});

test('a fresh remote expiry identifies the PC that must request permission again', () => {
  const expired = ubuntu('PERMISSION_EXPIRED');
  for (const state of ['LOCAL', 'CONNECTING', 'RECONNECTING']) {
    const snapshot = { state };
    const display = workspaceInputDisplay(snapshot, expired, 'LEFT');
    assert.deepEqual(display, { permission: 'peer-expired', platform: 'Ubuntu' });
    assert.equal(workspaceConnectionBadge(snapshot, display, false), 'input_permission_expired');
    assert.equal(workspaceConnectionNotice(snapshot, display, false, true), 'input_permission_peer_retry_help');
    assert.equal(workspaceConnectionNotice(snapshot, display, true, true), 'input_permission_retry_help');
  }
  assert.equal(workspaceInputDisplay({ state: 'CONNECTED', inputState: 'SEND_RECEIVE' }, expired, 'LEFT').permission, undefined);
  assert.equal(workspaceInputDisplay({ state: 'RECONNECTING' }, { ...expired, platform: 'windows' }, 'LEFT').permission, undefined);
  const waiting = { state: 'RECONNECTING' };
  assert.equal(workspaceConnectionNotice(waiting, workspaceInputDisplay(waiting, ubuntu(''), 'LEFT'), false, true), 'workspace_peer_waiting');
  assert.equal(workspaceInputDisplay(waiting, ubuntu('WAITING_PERMISSION'), 'LEFT').permission, 'peer');
});

test('above and below describe the same physical direction from both devices', () => {
  assert.equal(workspaceInputDisplay(ready('SEND_ONLY'), ubuntu('SEND_RECEIVE'), 'TOP').indicator, 'up');
  assert.equal(workspaceInputDisplay(ready('SEND_RECEIVE'), ubuntu('SEND_ONLY'), 'BOTTOM').indicator, 'up');
  assert.equal(workspaceInputDisplay(ready('SEND_ONLY'), ubuntu('SEND_RECEIVE'), 'BOTTOM').indicator, 'down');
  assert.equal(workspaceInputDisplay(ready('SEND_RECEIVE'), ubuntu('SEND_ONLY'), 'TOP').indicator, 'down');
});

test('vertical placement waits for fresh complementary choices without blocking legacy horizontal use', () => {
  const app = placement => ({ platform: 'windows', verticalLayout: true, placement });
  assert.equal(workspacePlacementNotice('RIGHT', { platform: 'windows' }), '');
  assert.equal(workspacePlacementNotice('BOTTOM', undefined), 'placementWaitingForPeer');
  assert.equal(workspacePlacementNotice('BOTTOM', { platform: 'windows' }), 'placementCheckVertical');
  assert.equal(workspacePlacementNotice('BOTTOM', app('HORIZONTAL')), 'placementMatchVertical');
  assert.equal(workspacePlacementNotice('BOTTOM', app('BOTTOM')), 'placementMatchVertical');
  assert.equal(workspacePlacementNotice('RIGHT', app('TOP')), 'placementMatchVertical');
  assert.equal(workspacePlacementNotice('BOTTOM', app('TOP')), '');
  assert.equal(workspacePlacementNotice('TOP', app('BOTTOM')), '');
  assert.equal(workspacePlacementNotice('BOTTOM', app(undefined)), ''); // opt-in g593
});

test('update notices separate deferred install, new agent verification and saved connection', () => {
  const display = {};
  const connected = { state: 'CONNECTED' };
  const waiting = { state: 'RECONNECTING' };
  for (const [snapshot, expected] of [
    [{ ...connected, updateStage: 'WAITING_SAFE_APPLY' }, 'workspace_update_waiting_apply'],
    [{ ...connected, updateStage: 'WAITING_SAFE_RESTART' }, 'workspace_update_waiting_restart'],
    [{ ...connected, updateOutcome: 'VERIFYING_AGENT' }, 'workspace_update_verifying_agent'],
    [{ ...connected, updateOutcome: 'AGENT_UNVERIFIED' }, 'workspace_update_agent_unverified'],
    [{ ...connected, updateOutcome: 'OUTCOME_UNKNOWN' }, 'workspace_update_unconfirmed'],
    [{ ...connected, updateOutcome: 'RECONNECTED' }, 'workspace_update_reconnected'],
    [{ ...waiting, updateOutcome: 'RECONNECTING' }, 'workspace_update_reconnecting'],
    [{ ...waiting, updateOutcome: 'WAITING_PERMISSION_PEER' }, 'input_permission_peer'],
    [{ state: 'LOCAL', updateOutcome: 'PERMISSION_EXPIRED' }, 'input_permission_retry_help'],
  ]) assert.equal(workspaceConnectionNotice(snapshot, display, false, true), expected);
  assert.equal(workspaceConnectionBadge({ ...connected, updateStage: 'WAITING_SAFE_APPLY' }, display, false), 'CONNECTED');
  assert.equal(workspaceConnectionNotice({ ...waiting, updateOutcome: 'OUTCOME_UNKNOWN' }, { permission: 'peer-expired' }, false, true), 'input_permission_peer_retry_help');
});

test('shared update progress distinguishes an installation, permission and reconnect outcome', () => {
  for (const [phase, state, notice, badge] of [
    ['CHECKING', 'CONNECTED', 'workspace_update_checking', 'CONNECTED'],
    ['INSTALLING', 'CONNECTED', 'workspace_update_installing', 'workspace_updating'],
    ['VERIFYING_AGENT', 'RECONNECTING', 'workspace_update_verifying_agent', 'RECONNECTING'],
    ['WAITING_PERMISSION_LOCAL', 'CONNECTING', 'input_permission_local', 'input_permission_waiting'],
    ['WAITING_PERMISSION_PEER', 'RECONNECTING', 'input_permission_peer', 'input_permission_waiting'],
    ['PERMISSION_EXPIRED_PEER', 'RECONNECTING', 'workspace_update_peer_permission_expired', 'input_permission_expired'],
    ['RECONNECTING', 'RECONNECTING', 'workspace_update_reconnecting', 'RECONNECTING'],
    ['PERMISSION_EXPIRED_PEER', 'CONNECTED', '', 'CONNECTED'],
    ['RECONNECTED', 'CONNECTED', 'workspace_update_reconnected', 'CONNECTED'],
  ]) {
    const snapshot = { state, updatePhase: phase, updateOutcome: 'OUTCOME_UNKNOWN' };
    assert.equal(workspaceUpdateNotice(snapshot), notice, phase);
    assert.equal(workspaceConnectionNotice(snapshot, {}, false, true), notice, phase);
    assert.equal(workspaceConnectionBadge(snapshot, {}, false), badge, phase);
  }
  const installing = { state: 'CONNECTING', updatePhase: 'INSTALLING' };
  assert.equal(workspaceConnectionNotice(installing, { permission: 'local' }, false, true), 'input_permission_local');
});

test('an unreachable switch target has a local-input notice after timeout', () => {
  const snapshot = { state: 'LOCAL', inputSwitchTimedOut: true };
  assert.equal(workspaceConnectionNotice(snapshot, {}, false, true), 'input_switch_timeout');
  assert.equal(workspaceConnectionBadge(snapshot, {}, false), 'LOCAL');
});

test('reconnect distinguishes a down link from an available peer and preserves approval notices', () => {
  const retry = {state:'RECONNECTING', peerAlias:'B', linkDown:true};
  assert.equal(workspaceConnectionNotice(retry, {}, false, true), 'workspace_network_wait');
  assert.equal(workspaceConnectionNotice({...retry, linkDown:false}, {}, false, true), 'workspace_reconnecting');
  assert.equal(workspaceConnectionNotice(retry, {permission:'local'}, false, true), 'input_permission_local');
  assert.equal(workspaceConnectionNotice(retry, {permission:'peer-expired'}, false, true), 'input_permission_peer_retry_help');
  assert.equal(workspaceConnectionNotice({...retry, state:'CONNECTED'}, {}, false, true), '');
});

test('listener recovery explains bind, discovery and persistence stages during reconnect', () => {
  for (const listenerStage of ['address_listener_bind_failed','address_listener_rebound','address_advertisement_unavailable','address_save_failed','address_discovery_unavailable','address_discovery_exhausted']) {
    const snapshot = {state:'RECONNECTING',peerAlias:'B',listenerStage};
    assert.equal(workspaceConnectionNotice(snapshot, {}, false, true), listenerStage);
    assert.equal(workspaceConnectionNotice({...snapshot,linkDown:true}, {}, false, true), 'workspace_network_wait');
    assert.equal(workspaceConnectionNotice({...snapshot,state:'CONNECTED'}, {}, false, true), '');
  }
});
