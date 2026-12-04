import assert from 'node:assert/strict';
import test from 'node:test';
import { workspaceInputDisplay } from './workspace-input.js';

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
