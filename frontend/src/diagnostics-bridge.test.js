import test from 'node:test';
import { createDiagnosticsController } from './diagnostics-controller.js';
import assert from 'node:assert/strict';
import { createDiagnosticsBridge, diagnosticNoticeCode } from './diagnostics-bridge.js';

const value = { schema: 'krasis.diagnostics/v1', code: 'ok', saved: true, received: false, transfer: 'NONE' };
test('diagnostics adapter strips paths and preserves pending and partial success', async () => {
  const calls = [];
  const bridge = createDiagnosticsBridge({
    DiagnosticsStatus: async () => ({ ...value, received: true, transfer: 'SENT', path: 'private', token: 'private' }),
    DiagnosticsExport: async peer => { calls.push(peer); return { ...value, code: 'queued', transfer: 'QUEUED' }; },
    DiagnosticsOpen: async (...args) => { calls.push(args); return value; },
  });
  assert.deepEqual(await bridge.status(), { ...value, received: true, transfer: 'SENT' });
  assert.equal((await bridge.export('a'.repeat(64))).transfer, 'QUEUED');
  await bridge.open('ignored arbitrary path');
  assert.deepEqual(calls, ['a'.repeat(64), []]);
  const partial = createDiagnosticsBridge({ DiagnosticsExport: async () => ({ ...value, code: 'send_failed', transfer: 'UNKNOWN' }) });
  assert.deepEqual(await partial.export('a'.repeat(64)), { ...value, code: 'send_failed', transfer: 'UNKNOWN' });
});
test('diagnostics adapter rejects malformed identities, payloads and native errors', async () => {
  let calls = 0;
  const bridge = createDiagnosticsBridge({ DiagnosticsExport: async () => { calls++; return value; } });
  for (const peer of [undefined, null, '../private', 'a'.repeat(65), { path: 'private' }]) {
    assert.equal((await bridge.export(peer)).code, 'invalid_peer');
  }
  assert.equal(calls, 0);
  for (const malformed of [{ ...value, schema: 'wrong' }, { ...value, saved: 'yes' }, { ...value, code: 'secret' }, { ...value, transfer: 'secret' }]) {
    assert.equal((await createDiagnosticsBridge({ DiagnosticsStatus: async () => malformed }).status()).code, 'unavailable');
  }
  const bad = createDiagnosticsBridge({ DiagnosticsStatus: async () => { throw new Error('private token'); } });
  assert.equal(JSON.stringify(await bad.status()).includes('private'), false);
});
test('diagnostics adapter does not queue overlapping export behind a status request', async () => {
  let finish;
  let sends = 0;
  const bridge = createDiagnosticsBridge({ DiagnosticsStatus: () => new Promise(resolve => { finish = resolve; }),
    DiagnosticsExport: async () => { sends++; return value; } });
  const pending = bridge.status();
  assert.equal((await bridge.export('')).code, 'busy');
  assert.equal(sends, 0);
  finish(value); await pending;
  assert.equal((await bridge.export('')).code, 'ok');
  assert.equal(sends, 1);
});

test('one-click collection has no caller target and completion requires fresh files', async () => {
  let args;
  const pending = { ...value, code: 'pending', transfer: 'NONE', collection: {state:'PENDING',localSaved:true,peerSaved:false} };
  const complete = { ...pending, code:'collected', received:true, collection:{state:'RECEIVED',localSaved:true,peerSaved:true} };
  const bridge = createDiagnosticsBridge({DiagnosticsCollect:async (...input) => {args=input;return {...pending,path:'private',id:'private'};},DiagnosticsStatus:async()=>complete});
  assert.deepEqual(await bridge.collect('untrusted target'), pending);
  assert.deepEqual(args, []);
  assert.deepEqual(await bridge.status(), complete);
  for (const malformed of [
    {...complete,collection:undefined}, {...complete,collection:{...complete.collection,peerSaved:false}},
    {...complete,collection:{...complete.collection,state:'PENDING'}}, {...pending,received:true},
    {...pending,collection:{...pending.collection,state:'private'}}, value,
  ]) assert.equal((await createDiagnosticsBridge({DiagnosticsCollect:async()=>malformed}).collect()).code,'unavailable');
  const partial = {...pending,code:'partial',collection:{state:'EXPIRED',localSaved:true,peerSaved:false}};
  assert.deepEqual(await createDiagnosticsBridge({DiagnosticsStatus:async()=>partial}).status(),partial);
});

test('background save is pending work and never advertises an unwritten local file', async () => {
  const saving = {...value,code:'saving',saved:false,collection:{state:'SAVING',localSaved:false,peerSaved:false}};
  assert.deepEqual(await createDiagnosticsBridge({DiagnosticsCollect:async()=>saving}).collect(),saving);
  for (const malformed of [{...saving,saved:true,collection:{...saving.collection,localSaved:true}},
    {...saving,collection:{...saving.collection,state:'PENDING'}}]) {
    assert.equal((await createDiagnosticsBridge({DiagnosticsCollect:async()=>malformed}).collect()).code,'unavailable');
  }
});

test('a completed local fallback is partial, not still busy or unsaved', async () => {
  for (const code of ['busy', 'save_failed']) {
    const result = {...value, code, collection:{state:'FAILED',localSaved:true,peerSaved:false}};
    const bridge = createDiagnosticsBridge({DiagnosticsStatus:async()=>result});
    const status = await bridge.status();
    assert.equal(status.code, code);
    assert.equal(diagnosticNoticeCode(status), 'partial');
    assert.equal(diagnosticNoticeCode({...result, collection:{...result.collection, localSaved:false}, saved:false}), code);
    assert.equal(diagnosticNoticeCode({...value, code}), code);
    assert.equal(diagnosticNoticeCode({...result, code:'storage_limit'}), 'storage_limit');
  }
});

for (const state of ['SAVING', 'PENDING']) {
  test('failed status keeps ' + state + ' eligible for polling without repeating collection', async () => {
    const saved = state === 'PENDING';
    const start = {...value, code:state.toLowerCase(), saved, collection:{state, localSaved:saved, peerSaved:false}};
    const done = {...value, code:'collected', received:true, collection:{state:'RECEIVED', localSaved:true, peerSaved:true}};
    let starts = 0, reads = 0;
    const bridge = createDiagnosticsBridge({
      DiagnosticsCollect: async () => { starts++; return start; },
      DiagnosticsStatus: async () => {
        if (++reads === 1) throw new Error('connection lost');
        if (reads === 2) return {...value, code:'busy', saved:false};
        return done;
      },
    });
    const view = {};
    const run = createDiagnosticsController({bridge:()=>bridge, active:()=>true, view});
    await run('collect');
    for (const notice of ['diag_unavailable', 'diag_busy']) {
      await run('status', true);
      assert.equal(view.notice, notice);
      assert.deepEqual(view.value, start);
    }
    await run('status', true);
    assert.deepEqual(view.value, done);
    assert.equal(view.notice, 'diag_collected');
    assert.equal(starts, 1);
  });
}
