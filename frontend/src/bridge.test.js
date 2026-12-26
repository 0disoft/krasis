import test from 'node:test';
import assert from 'node:assert/strict';
import { createBridge } from './bridge.js';

const peer = { alias: 'B', fingerprint: 'a'.repeat(64) };
const snapshot = state => ({ schema: 'krasis.desktop/v1', state, peerAlias: '', peers: [peer], code: 'ok', notice: '' });
test('only a settled input permission expiry offers a fresh request', async () => {
  for (const [state, stopReason, expected] of [
    ['LOCAL', 'input_permission_expired', true], ['LOCAL', 'display_change', false],
    ['FAULTED', 'input_permission_expired', false], ['CONNECTING', 'input_permission_expired', false],
  ]) {
    const bridge = createBridge({ Refresh: () => ({ ...snapshot(state), stopReason }), Connect() {}, Disconnect() {} });
    assert.equal((await bridge.refresh()).inputPermissionExpired, expected);
  }
});
test('confirmed stopped and unconfirmed cleanup remain distinct health observations', async () => {
  for (const inputSetup of ['SERVICE_STOPPED','SERVICE_RECOVERY_REQUIRED']) {
    const bridge=createBridge({Refresh:async()=>({...snapshot('LOCAL'),inputSetup}),Connect(){},Disconnect(){}});
    assert.equal((await bridge.refresh()).inputSetup,inputSetup);
  }
});
test('last installation result stays separate from healthy input and strips unknown details', async () => {
  for (const code of ['input_refresh_cancelled','input_refresh_failed','ok',undefined,'private path']) {
    const bridge = createBridge({Refresh: async () => ({...snapshot('LOCAL'),inputSetup:'READY',inputAttemptCode:code}),Connect(){},Disconnect(){}});
    const value = await bridge.refresh();
    assert.equal(value.inputSetup,'READY');
    assert.equal(value.inputAttemptCode,code === undefined ? '' : code === 'private path' ? 'unknown' : code);
  }
});
test('manual refresh uses a dedicated read while periodic polling stays cached', async () => {
  const calls = [];
  const bridge = createBridge({
    Refresh: async () => { calls.push('cached'); return snapshot('LOCAL'); },
    RefreshNow: async () => { calls.push('fresh'); return {...snapshot('LOCAL'), inputRefreshCode:'input_refresh_cancelled', reconnectCode:'not_attempted'}; },
    Connect() { assert.fail('refresh connected'); }, Disconnect() { assert.fail('refresh disconnected'); }, Restart() { assert.fail('refresh restarted'); },
  });
  await bridge.refresh();
  const fresh = await bridge.refreshNow();
  assert.deepEqual(calls,['cached','fresh']);
  assert.equal(fresh.inputRefreshCode,'input_refresh_cancelled');
  assert.equal(fresh.reconnectCode,'not_attempted');
});
test('native adapter preserves authoritative connecting state and narrows output', async () => {
  const calls = [];
  const bridge = createBridge({ Refresh: async () => ({ ...snapshot('LOCAL'), token: 'not-rendered' }),
    Connect: async (...args) => { calls.push(args); return snapshot('CONNECTING'); },
    Disconnect: async () => snapshot('LOCAL') });
  assert.equal((await bridge.refresh()).token, undefined);
  assert.equal((await bridge.connect(peer)).state, 'CONNECTING');
  assert.deepEqual(calls, [[peer.alias, peer.fingerprint]]);
  assert.equal((await bridge.disconnect()).state, 'LOCAL');
});

test('resume persistence warning stays separate from connection success and strips unknown values', async () => {
	for (const state of ['FAILED','SAVED','private path',undefined]) {
		const bridge = createBridge({Refresh: async () => ({...snapshot('CONNECTED'),resumeState:state}), Connect() {}, Disconnect() {}});
		const value = await bridge.refresh();
		assert.equal(value.state,'CONNECTED');
		assert.equal(value.code,'ok');
		assert.equal(value.resumeState,['FAILED','SAVED'].includes(state) ? state : 'UNKNOWN');
	}
});
test('missing binding, malformed snapshot and native failures never become mock success', async () => {
  assert.throws(() => createBridge(undefined), /bridge_unavailable/);
  const binding = { Refresh: async () => ({ state: 'CONNECTED' }), Connect() {}, Disconnect() {} };
  await assert.rejects(createBridge(binding).refresh(), /bridge_protocol/);
  binding.Refresh = async () => { throw new Error('private token'); };
  await assert.rejects(createBridge(binding).refresh(), { message: 'bridge_failed' });
});
test('overlapping mutations are rejected while cached reads remain independent', async () => {
  let finish;
  const binding = { Refresh: async () => snapshot('CONNECTING'),
    Connect: () => new Promise(resolve => { finish = resolve; }), Disconnect: async () => snapshot('LOCAL') };
  const bridge = createBridge(binding);
  const pending = bridge.connect(peer);
  await assert.rejects(bridge.disconnect(), /bridge_busy/);
  assert.equal((await bridge.refresh()).state, 'CONNECTING');
  finish(snapshot('CONNECTING')); await pending;
  await assert.rejects(bridge.connect({ alias: 'B' }), /bridge_invalid_peer/);
  assert.equal((await bridge.disconnect()).state, 'LOCAL');
});

test('a delayed cached read cannot replace the revision returned by an action', async () => {
  let finish;
  const bridge = createBridge({ Refresh: () => new Promise(resolve => { finish = resolve; }),
    Connect() {}, Disconnect: async () => ({...snapshot('LOCAL'), revision:12}) });
  const pending = bridge.refresh();
  await assert.rejects(bridge.refresh(), /bridge_busy/);
  assert.equal((await bridge.disconnect()).revision, 12);
  finish({...snapshot('CONNECTED'), revision:11});
  const stale = await pending;
  assert.equal(stale.state, 'LOCAL');
  assert.equal(stale.revision, 12);
});

test('older native projections cannot replace newer state or mutate the accepted cache', async () => {
  const values = [{ ...snapshot('CONNECTED'), revision: 8 }, { ...snapshot('RECONNECTING'), revision: 7 },
    { ...snapshot('LOCAL'), revision: 9 }];
  const bridge = createBridge({ Refresh: async () => values.shift(), Connect() {}, Disconnect() {} });
  const accepted = await bridge.refresh();
  accepted.state = 'FAULTED'; accepted.peers[0].alias = 'mutated';
  const stale = await bridge.refresh();
  assert.equal(stale.state, 'CONNECTED'); assert.equal(stale.revision, 8); assert.equal(stale.peers[0].alias, 'B');
  assert.equal((await bridge.refresh()).revision, 9);
});

test('invalid revision is rejected and transport queries never invoke disconnect', async () => {
  let disconnects = 0;
  const bridge = createBridge({ Refresh: async () => ({ ...snapshot('CONNECTED'), revision: -1 }),
    Connect() {}, Disconnect() { disconnects++; } });
  await assert.rejects(bridge.refresh(), /bridge_protocol/);
  assert.equal(disconnects, 0);
});

test('input mode follows fallback and unknown values cannot imply PIN support', async () => {
  let mode = 'PROTECTED';
  const bridge = createBridge({ Refresh: async () => ({...snapshot('CONNECTED'), inputBackend: mode}), Connect() {}, Disconnect() {} });
  assert.equal((await bridge.refresh()).inputBackend, 'PROTECTED');
  mode = 'PORTABLE';
  assert.equal((await bridge.refresh()).inputBackend, 'PORTABLE');
  for (mode of [undefined, 'private path', {state:'PROTECTED'}]) {
    assert.equal((await bridge.refresh()).inputBackend, 'UNKNOWN');
  }
});

test('protected input refresh keeps cancellation and pending outcomes explicit', async () => {
  let setup = 'CANCELLED';
  let calls = 0;
  const bridge = createBridge({ Refresh: async () => snapshot('LOCAL'), Connect() {}, Disconnect() {},
    InputRefresh: async () => { calls++; return {...snapshot('LOCAL'), inputSetup:setup, diagnosticPath:'private', code:'input_refresh_cancelled'}; } });
  const cancelled = await bridge.inputRefresh();
  assert.equal(cancelled.inputSetup,'CANCELLED');
  assert.equal(cancelled.code,'input_refresh_cancelled');
  assert.equal(cancelled.diagnosticPath,undefined);
  setup = 'PENDING';
  assert.equal((await bridge.inputRefresh()).inputSetup,'PENDING');
  setup = 'private native failure';
  assert.equal((await bridge.inputRefresh()).inputSetup,'UNKNOWN');
  assert.equal(calls,3);
});


test('boundary reasons are allowlisted and only visible while connected', async () => {
  for (const [state, reason, expected] of [['CONNECTED', 'LOCAL_MENU', 'LOCAL_MENU'], ['CONNECTED', '/private/path', ''], ['LOCAL', 'PRESSED_INPUT', '']]) {
    const bridge = createBridge({ Refresh: async () => ({...snapshot(state), boundaryBlocked:reason}), Connect() {}, Disconnect() {} });
    assert.equal((await bridge.refresh()).boundaryBlocked, expected);
  }
});

test('maintenance projections preserve separate outcomes and narrow unknown details', async () => {
  for (const [inputRefreshCode,reconnectCode,expectedRefresh,expectedReconnect] of [
    ['input_refresh_failed','outcome_unknown','input_refresh_failed','outcome_unknown'],
    ['ok','stale_peer','ok','stale_peer'],
    ['input_refresh_pending','not_attempted','input_refresh_pending','not_attempted'],
    ['ok','input_refresh_wait_expired','ok','input_refresh_wait_expired'],
    ['input_refresh_pending','input_refresh_restore_failed','input_refresh_pending','input_refresh_restore_failed'],
    ['/private/path',{error:'private'},'unknown','unknown'],
    [undefined,undefined,'',''],
  ]) {
    const bridge = createBridge({Refresh:async () => ({...snapshot('LOCAL'),inputRefreshCode,reconnectCode}),Connect() {},Disconnect() {}});
    const value = await bridge.refresh();
    assert.equal(value.inputRefreshCode,expectedRefresh);
    assert.equal(value.reconnectCode,expectedReconnect);
  }
});

test('keeps the optional expiry only on a paired peer, not as a local input state', async () => {
  const bridge = createBridge({
    Refresh: () => ({
      ...snapshot('RECONNECTING'),
      inputState: 'PERMISSION_EXPIRED',
      peers: [{ ...peer, platform: 'ubuntu', inputState: 'PERMISSION_EXPIRED' }],
    }),
    Connect() {}, Disconnect() {},
  });
  const status = await bridge.refresh();
  assert.equal(status.inputState, undefined);
  assert.equal(status.inputPermissionExpired, false);
  assert.equal(status.peers[0].inputState, 'PERMISSION_EXPIRED');
});

test('capability hints and permission/readiness are projected independently', async () => {
  let reported = { ...peer, layout: 'HORIZONTAL', imageClipboard: true, releaseUpdates: 'APT', clipboardReady: false, peerUpdateAllowed: false };
  const bridge = createBridge({ Refresh: () => ({ ...snapshot('LOCAL'), peers: [reported] }), Connect() {}, Disconnect() {} });
  assert.deepEqual((await bridge.refresh()).peers[0], { ...peer, layout: 'HORIZONTAL', imageClipboard: true, releaseUpdates: 'APT' });
  reported = { ...reported, clipboardReady: true, peerUpdateAllowed: true, layout: 'unsupported', releaseUpdates: 'custom' };
  assert.deepEqual((await bridge.refresh()).peers[0], { ...peer, imageClipboard: true, clipboardReady: true, peerUpdateAllowed: true });
  reported = peer;
  assert.deepEqual((await bridge.refresh()).peers[0], peer);
});

test('update install stage and replacement outcome are independent and optional', async () => {
  for (const [stage, outcome, expectedStage, expectedOutcome] of [
    ['WAITING_SAFE_RESTART', undefined, 'WAITING_SAFE_RESTART', ''],
    ['WAITING_SAFE_APPLY', undefined, 'WAITING_SAFE_APPLY', ''],
    [undefined, 'VERIFYING_AGENT', '', 'VERIFYING_AGENT'],
    [undefined, 'RECONNECTED', '', 'RECONNECTED'],
    ['unsupported', 'private details', '', ''],
  ]) {
    const bridge = createBridge({
      Refresh: () => ({ ...snapshot('CONNECTED'), updateStage: stage, updateOutcome: outcome }),
      Connect() {}, Disconnect() {},
    });
    const result = await bridge.refresh();
    assert.equal(result.updateStage, expectedStage);
    assert.equal(result.updateOutcome, expectedOutcome);
  }
});

test('the native bridge accepts only known optional update phases', async () => {
  for (const updatePhase of ['RESTARTING', 'PERMISSION_EXPIRED_PEER', undefined, 'private path', ['RESTARTING']]) {
    const bridge = createBridge({
      Refresh: () => ({ ...snapshot('LOCAL'), updatePhase, updateOutcome: 'RECONNECTING' }),
      Connect() {}, Disconnect() {},
    });
    const value = await bridge.refresh();
    assert.equal(value.updatePhase, ['RESTARTING', 'PERMISSION_EXPIRED_PEER'].includes(updatePhase) ? updatePhase : undefined);
    assert.equal(value.updateOutcome, 'RECONNECTING');
  }
});

test('a delayed status cannot replace or mutate a newer input switch outcome', async () => {
  let finish;
  const target = peer.fingerprint;
  const bridge = createBridge({
    Refresh: () => new Promise(resolve => { finish = resolve; }),
    Connect() {},
    Disconnect: async () => ({ ...snapshot('LOCAL'), revision: 12, inputSwitch: { target, phase: 'LOCAL', reason: 'cancelled' } }),
  });
  const pending = bridge.refresh();
  const current = await bridge.disconnect();
  assert.equal(current.inputSwitch.reason, 'cancelled');
  current.inputSwitch.phase = 'RELEASING';
  finish({ ...snapshot('DISCONNECTING'), revision: 11, inputSwitch: { target, phase: 'RELEASING' } });
  assert.deepEqual((await pending).inputSwitch, { target, phase: 'LOCAL', reason: 'cancelled' });
});

test('only a current reconnect accepts explicit link-down evidence', async () => {
  for (const [state, linkDown, expected] of [
    ['RECONNECTING', true, true], ['RECONNECTING', 'true', undefined],
    ['CONNECTED', true, undefined], ['FAULTED', true, undefined],
  ]) {
    const bridge = createBridge({Refresh: () => ({...snapshot(state), linkDown}), Connect() {}, Disconnect() {}});
    assert.equal((await bridge.refresh()).linkDown, expected);
  }
});

test('listener hints are limited to known stages of a current reconnect', async () => {
  for (const [state, listenerStage, expected] of [
    ['RECONNECTING', 'address_listener_rebound', 'address_listener_rebound'],
    ['RECONNECTING', 'unknown', undefined],
    ['CONNECTED', 'address_listener_bind_failed', undefined],
  ]) {
    const bridge = createBridge({Refresh: () => ({...snapshot(state), listenerStage}), Connect() {}, Disconnect() {}});
    assert.equal((await bridge.refresh()).listenerStage, expected);
  }
});

test('capture phase only accompanies a live connection', async () => {
  for (const [state, capturePhase, expected] of [
    ['CONNECTED','MOTION_PAUSED','MOTION_PAUSED'], ['CONNECTED','CLICK_CANCELED','CLICK_CANCELED'],
    ['CONNECTED','DELAYED','DELAYED'], ['CONNECTED','INPUT_RECOVERY','INPUT_RECOVERY'],
    ['RECONNECTING','INPUT_RECOVERY',''], ['LOCAL','DELAYED',''], ['CONNECTED','unknown','']
  ]) {
    const bridge = createBridge({ Refresh: () => ({...snapshot(state),capturePhase}), Connect() {}, Disconnect() {} });
    assert.equal((await bridge.refresh()).capturePhase, expected);
  }
});
