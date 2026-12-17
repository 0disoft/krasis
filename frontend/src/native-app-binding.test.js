import assert from 'node:assert/strict';
import test from 'node:test';
import { bridge as createWorkspaceBridge } from './workspace-services.js';

test('manual refresh uses the actual app binding rather than a test-only native mock', async () => {
  const calls = [];
  const snapshot = { schema: 'krasis.desktop/v1', state: 'LOCAL', peerAlias: '', peers: [], code: 'ok', notice: '' };
  const Call = { ByName: async method => { calls.push(method); return snapshot; } };
  const bridge = createWorkspaceBridge(Call, 'WorkspaceService.');
  await bridge.refresh();
  const result = await bridge.refreshNow();
  assert.deepEqual(calls, ['WorkspaceService.Refresh', 'WorkspaceService.RefreshNow']);
  assert.equal(result.state, 'LOCAL');
  assert.equal(result.code, 'ok');
});

test('switch sends the exact selection through one native method and exposes local timeout', async () => {
  const peer = { alias: 'Living room', fingerprint: 'b'.repeat(64) };
  const calls = [];
  const Call = { ByName: async (...args) => {
    calls.push(args);
    const switching = args[0] === 'WorkspaceService.SwitchInput';
    return { schema: 'krasis.desktop/v1', state: switching ? 'CONNECTING' : 'LOCAL',
      peerAlias: switching ? peer.alias : '', peers: [peer], code: 'ok', notice: '',
      ...(!switching ? { stopReason: 'input_switch_timeout' } : {}) };
  }};
  const bridge = createWorkspaceBridge(Call, 'WorkspaceService.');
  await assert.rejects(bridge.switchInput({ alias: peer.alias }), /bridge_invalid_peer/);
  const started = await bridge.switchInput(peer);
  assert.deepEqual(calls, [['WorkspaceService.SwitchInput', peer.alias, peer.fingerprint]]);
  assert.equal(started.state, 'CONNECTING');
  assert.equal(started.peerAlias, peer.alias);
  assert.equal((await bridge.refresh()).inputSwitchTimedOut, true);
});
