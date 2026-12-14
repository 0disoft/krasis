import assert from 'node:assert/strict';
import test from 'node:test';
import { inputSwitchInProgress, inputSwitchNotice, readInputSwitchStatus } from './input-switch-status.js';
import { workspaceConnectionBadge, workspaceConnectionNotice, workspaceDisplaySnapshot, workspaceInputDisplay } from './workspace-input.js';
import { nativeText } from './native-i18n.js';

const target = 'a'.repeat(64);
const peer = { inputState: 'PERMISSION_EXPIRED', platform: 'ubuntu' };

test('the current switch overrides a previous peer prompt', () => {
  const snapshot = { state: 'CONNECTING', inputSwitch: readInputSwitchStatus({ target, phase: 'CONNECTING' }) };
  const display = workspaceInputDisplay(snapshot, peer, 'RIGHT');
  assert.equal(display.permission, undefined);
  assert.equal(workspaceConnectionBadge(snapshot, display, false), 'CONNECTING');
  assert.equal(workspaceConnectionNotice(snapshot, display, false, true), 'switch_progress_connecting');
});

test('permission and release outcomes retain their own notices', () => {
  for (const [phase, state, reason, running, permission, expected] of [
    ['RELEASING', 'DISCONNECTING', '', true, undefined, 'releasing'],
    ['WAITING_LOCAL_PERMISSION', 'CONNECTING', '', true, 'local', 'waiting_local'],
    ['WAITING_PEER_PERMISSION', 'CONNECTING', '', true, 'peer', 'waiting_peer'],
    ['PEER_PERMISSION_EXPIRED', 'RECONNECTING', 'peer_permission_expired', true, 'peer-expired', 'peer_expired'],
    ['STOPPING', 'DISCONNECTING', 'connection_timeout', true, undefined, 'stopping'],
    ['CONNECTED', 'CONNECTED', '', false, undefined, 'connected'],
    ['LOCAL', 'LOCAL', 'peer_permission_expired', false, undefined, 'local_peer_expired'],
    ['LOCAL', 'LOCAL', 'local_permission_expired', false, undefined, 'local_expired'],
    ['LOCAL', 'LOCAL', 'cancelled', false, undefined, 'cancelled'],
    ['RECOVERY_REQUIRED', 'FAULTED', 'release_failed', false, undefined, 'release_failed'],
  ]) {
    const inputSwitch = readInputSwitchStatus({ target, phase, reason });
    const snapshot = { state, inputSwitch };
    const key = 'switch_progress_' + expected;
    const display = workspaceInputDisplay(snapshot, peer, 'RIGHT');
    assert.equal(display.permission, permission, phase);
    assert.equal(inputSwitchInProgress(inputSwitch), running, phase);
    assert.equal(inputSwitchNotice(inputSwitch), key, phase);
    assert.equal(workspaceConnectionNotice(snapshot, display, false, true), key, phase);
    for (const locale of ['en', 'ko']) assert.notEqual(nativeText(locale, key), nativeText(locale, 'unavailable'));
  }
});

test('older or malformed workspace snapshots keep their legacy rendering', () => {
  for (const value of [null, {}, { target: 'invalid', phase: 'RELEASING' }, { target, phase: 'constructor' }]) {
    assert.equal(readInputSwitchStatus(value), null);
  }
  assert.equal(readInputSwitchStatus({ target, phase: 'LOCAL', reason: 'constructor' }).reason, '');
  const snapshot = { state: 'RECONNECTING' };
  const display = workspaceInputDisplay(snapshot, peer, 'RIGHT');
  assert.equal(workspaceConnectionNotice(snapshot, display, false, true), 'input_permission_peer_retry_help');
});

test('a completed switch cannot mask a different selected peer’s permission prompt', () => {
  const snapshot = { state: 'LOCAL', inputSwitch: { target, phase: 'LOCAL', reason: 'cancelled' } };
  for (const [inputState, badge, notice] of [
    ['WAITING_PERMISSION', 'input_permission_waiting', 'input_permission_peer'],
    ['PERMISSION_EXPIRED', 'input_permission_expired', 'input_permission_peer_retry_help'],
  ]) {
    const selected = { platform: 'ubuntu', fingerprint: 'b'.repeat(64), inputState };
    const view = workspaceDisplaySnapshot(snapshot, selected);
    const display = workspaceInputDisplay(view, selected, 'RIGHT');
    assert.equal(workspaceConnectionBadge(view, display, false), badge);
    assert.equal(workspaceConnectionNotice(view, display, false, true), notice);
    assert.equal(inputSwitchNotice(view.inputSwitch), '');
    assert.equal(workspaceDisplaySnapshot(snapshot, { ...selected, fingerprint: target }), snapshot);
    const pending = { state: 'CONNECTING', inputSwitch: { target, phase: 'CONNECTING' } };
    assert.equal(workspaceDisplaySnapshot(pending, selected), pending);
  }
  assert.equal(snapshot.inputSwitch.reason, 'cancelled');
});
