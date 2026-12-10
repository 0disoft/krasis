import test from 'node:test';
import assert from 'node:assert/strict';
import { workspaceInputDefault, workspaceTargets } from './workspace-profiles.js';

test('a workspace profile defaults only to a paired local input target', () => {
  const a = {fingerprint: 'laptop'};
  const b = {fingerprint: 'desktop'};
  const local = {code: 'ok', state: 'LOCAL', peers: [a, b]};
  const home = {inputPeer: a.fingerprint, filePeer: b.fingerprint};
  const study = {inputPeer: 'other laptop', filePeer: ''};
  const profiles = {active: 'HOME', home, study};

  assert.equal(workspaceInputDefault(local, profiles), a.fingerprint);
  assert.equal(workspaceTargets(profiles).filePeer, b.fingerprint);
  assert.equal(workspaceInputDefault({...local, peers: [b]}, profiles), '');
  assert.equal(workspaceInputDefault(local, {...profiles, active: 'STUDY'}), '');
  assert.equal(workspaceTargets({...profiles, active: 'ALL'}), undefined);
  assert.equal(workspaceInputDefault({...local, code: 'unavailable'}, profiles), undefined);
  for (const state of ['CONNECTING', 'CONNECTED', 'RECONNECTING', 'RECOVERY_REQUIRED']) {
    assert.equal(workspaceInputDefault({...local, state}, profiles), undefined);
  }
});
