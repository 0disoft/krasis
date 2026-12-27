import test from 'node:test';
import assert from 'node:assert/strict';
import { workspaceCadence, createWorkspacePoll, createPollLanes, pollStatus, workspaceIdentity, workspacePeerSelection } from './workspace-poll.js';
import { createOperationGate } from './operation-gate.js';
import { createBridge } from './bridge.js';

function deferred() {
  let resolve, reject;
  const promise = new Promise((yes, no) => { resolve = yes; reject = no; });
  return {promise, resolve, reject};
}
const snapshot = (state, revision) => ({schema:'krasis.desktop/v1', state, revision, peerAlias:'', peers:[], code:'ok', notice:''});

test('a connection started outside the workspace selects the actual session peer', () => {
  const first = {alias:'A', fingerprint:'a'.repeat(64)};
  const second = {alias:'B', fingerprint:'b'.repeat(64)};
  const local = {...snapshot('LOCAL', 1), peers:[first, second]};

  assert.equal(workspacePeerSelection(local, second.fingerprint), second.fingerprint);
  for (const state of ['CONNECTING', 'CONNECTED', 'RECONNECTING']) {
    const active = {...local, state, peerAlias:first.alias};
    assert.equal(workspacePeerSelection(active, second.fingerprint), first.fingerprint);
    assert.equal(workspacePeerSelection({...active, peers:[second]}, second.fingerprint), '');
  }
});

test('disconnect starts during a delayed workspace read and its result stays visible', async () => {
  const query = deferred(), calls = [], applied = [];
  let busy = false;
  const bridge = createBridge({
    Refresh: () => { calls.push('refresh'); return query.promise; },
    Connect() {},
    Disconnect: async () => { calls.push('disconnect'); return snapshot('LOCAL', 8); },
  });
  const poll = createWorkspacePoll({read:bridge.refresh, ready:()=>!busy, apply:v=>applied.push(v), failed:()=>assert.fail('stale poll failure')});
  const operation = createOperationGate(value => { busy = value; if (value) poll.invalidate(); });
  const reading = poll.refresh();
  await poll.refresh(); // No overlapping cached read.
  assert.equal(busy, false);
  await operation(async () => applied.push(await bridge.disconnect()));
  assert.deepEqual(calls, ['refresh','disconnect']);
  query.resolve(snapshot('CONNECTED', 7));
  await reading;
  assert.deepEqual(applied.map(v=>v.state), ['LOCAL']);
  assert.equal(busy, false);
});

test('an old refresh failure cannot erase an action result and the next read recovers', async () => {
  const query = deferred(), applied = [];
  let failed = 0, next = query.promise;
  const poll = createWorkspacePoll({read:()=>next, ready:()=>true, apply:v=>applied.push(v), failed:()=>failed++});
  const reading = poll.refresh();
  poll.invalidate();
  query.reject(Error('late IPC failure'));
  await reading;
  assert.equal(failed, 0);
  next = Promise.reject(Error('current IPC failure'));
  await poll.refresh();
  assert.equal(failed, 1);
  next = Promise.resolve(snapshot('CONNECTED', 9));
  await poll.refresh();
  assert.equal(applied[0].revision, 9);
});

test('a read cannot update a disposed or busy workspace', async () => {
  const query = deferred();
  let ready = true;
  const poll = createWorkspacePoll({read:()=>query.promise, ready:()=>ready,
    apply:()=>assert.fail('applied while blocked'), failed:()=>assert.fail('reported while blocked')});
  const reading = poll.refresh();
  ready = false;
  query.resolve(snapshot('LOCAL', 3));
  await reading;
});

test('independent status lanes start together and settle despite one failed lane', async () => {
  const slow = deferred(), calls = [];
  const cycle = pollStatus([
    async () => { calls.push('workspace'); await slow.promise; calls.push('layout'); },
    async () => { calls.push('clipboard'); throw Error('offline'); },
    async () => { calls.push('pairing'); },
    async () => { calls.push('diagnostics'); },
    async () => { calls.push('replacement'); },
  ]);
  assert.deepEqual(calls, ['workspace','clipboard','pairing','diagnostics','replacement']);
  slow.resolve();
  const results = await cycle;
  assert.equal(calls.at(-1), 'layout');
  assert.deepEqual(results.map(v=>v.status), ['fulfilled','rejected','fulfilled','fulfilled','fulfilled']);
});

test('slow lanes are isolated and a shorter active interval takes effect immediately', async () => {
  let now = 0;
  const poll = createPollLanes(() => now);
  const blocked = deferred();
  const waiting = poll('files', 1500, () => blocked.promise);
  const calls = [];
  const read = () => calls.push(now);
  await poll('state', 1500, read);
  now = 250;
  assert.equal(poll('state', 1500, read), undefined);
  await poll('state', 250, read);
  assert.equal(poll('files', 0, read, true), undefined);
  now = 260;
  await poll('state', 1500, read, true);
  blocked.reject(Error('unavailable'));
  await waiting;
  await poll('files', 0, read);
  assert.deepEqual(calls, [0, 250, 260, 260]);
});

test('background windows slow down only while the connection is stable',()=>{
  for (const state of ['CONNECTING','RECONNECTING','DISCONNECTING']) {
    assert.equal(workspaceCadence(state,false,false).connection,250);
  }
  assert.equal(workspaceCadence('LOCAL',true,false).tick,250);
  assert.equal(workspaceCadence('CONNECTED',false,false).connection,4000);
  assert.equal(workspaceCadence('CONNECTED',false,true).connection,1500);
});

test('coalesced native invalidations discard an in-flight stale read and fetch once', async () => {
  const q = deferred(), applied = [];
  let reads = 0;
  const poll = createWorkspacePoll({read:()=> ++reads===1 ? q.promise : Promise.resolve(2), ready:()=>true,
    apply:v=>applied.push(v), failed:()=>assert.fail()});
  const first = poll.refresh();
  await poll.refresh(true);
  await poll.refresh(true);
  q.resolve(1);
  await first;
  assert.deepEqual(applied,[2]);
  assert.equal(reads,2);
  assert.equal(workspaceCadence('LOCAL',false,false,true).connection,10000);
});

test('session identity survives rename and keeps the local choice separate during recovery', () => {
  const renamed = {alias:'New', fingerprint:'a'.repeat(64)};
  const chosen = {alias:'Laptop', fingerprint:'b'.repeat(64)};
  const live = {...snapshot('RECONNECTING', 1), peerAlias:'Old', activeFingerprint:renamed.fingerprint, peers:[chosen,renamed]};
  assert.equal(workspaceIdentity(live).active, renamed);
  assert.equal(workspacePeerSelection(live, chosen.fingerprint), renamed.fingerprint);
  const expired = {...live, state:'LOCAL', inputPermissionExpired:true};
  assert.equal(workspaceIdentity(expired).active, undefined);
  assert.equal(workspaceIdentity(expired).permission, renamed);
  assert.equal(workspacePeerSelection(expired, chosen.fingerprint), chosen.fingerprint);
  assert.equal(workspacePeerSelection(expired, ''), renamed.fingerprint);
  assert.equal(workspaceIdentity({...expired, inputPermissionExpired:false}).permission, undefined);
});

test('revocation, alias reuse, conflicting ownership and ambiguous legacy names block targeting', () => {
  const a = {alias:'A', fingerprint:'a'.repeat(64)};
  const b = {alias:'B', fingerprint:'b'.repeat(64)};
  const legacy = {...snapshot('CONNECTED', 1), peerAlias:'A', peers:[a,b]};
  assert.equal(workspaceIdentity(legacy).active, a);
  for (const data of [
    {peers:[a,{...b,alias:'A'}]}, {peers:[b]}, {activeFingerprint:b.fingerprint},
    {activeFingerprint:b.fingerprint, peers:[a]}, {peers:[a,{...b,inputConnected:true}]},
    {activeFingerprint:a.fingerprint, peers:[a,{...a,alias:'Duplicate'}]},
    {state:'LOCAL', inputPermissionExpired:true, activeFingerprint:b.fingerprint, peers:[a]},
  ]) {
    const current = {...legacy,...data};
    assert.deepEqual(workspaceIdentity(current), {blocked:true});
    assert.equal(workspacePeerSelection(current,b.fingerprint), '');
  }
});

test('bridge validates optional session identity and ignores late older identities', async () => {
  const a = {alias:'A', fingerprint:'a'.repeat(64)};
  const b = {alias:'B', fingerprint:'b'.repeat(64)};
  const current = {...snapshot('CONNECTED',2), peerAlias:'B', peers:[a,b], activeFingerprint:b.fingerprint};
  let value = current;
  const bridge = createBridge({Refresh:async()=>value,Connect(){},Disconnect(){}});
  assert.equal(workspaceIdentity(await bridge.refresh()).active.fingerprint,b.fingerprint);
  value = {...current, revision:1, peerAlias:'A', activeFingerprint:a.fingerprint};
  assert.equal(workspaceIdentity(await bridge.refresh()).active.fingerprint,b.fingerprint);
  for (const activeFingerprint of [null, '', 1, 'x'.repeat(64), a.fingerprint.slice(1)]) {
    value = {...current, revision:3, activeFingerprint};
    await assert.rejects(bridge.refresh(), /bridge_protocol/);
  }
});
