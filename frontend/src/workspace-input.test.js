import assert from 'node:assert/strict';
import test from 'node:test';
import { workspaceConnectionBadge, workspaceConnectionNotice, workspaceInputDisplay } from './workspace-input.js';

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
