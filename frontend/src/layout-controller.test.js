import test from 'node:test';
import assert from 'node:assert/strict';
import { createLayoutBridge } from './layout-bridge.js';
import { createLayoutController, hasSavedLayout } from './layout-controller.js';
import { createOperationGate } from './operation-gate.js';

const peer = 'a'.repeat(64), other = 'b'.repeat(64);
const value = edge => ({ edge, rearm:32, code:'ok' });
function fixture() {
  let selected = peer, local = true, finish;
  const applied = [], calls = [], busy = [];
  const bridge = createLayoutBridge({
    LayoutStatus: () => { calls.push('read'); return new Promise(resolve => { finish = resolve; }); },
    LayoutSet: async (id, edge) => { calls.push(['set',id,edge]); return value(edge); },
    LayoutRearm: async (id, distance) => { calls.push(['rearm',id,distance]); return {...value('RIGHT'),rearm:distance}; },
  });
  const controller = createLayoutController(bridge, createOperationGate(v => busy.push(v)), {
    currentPeer: () => selected, canChange: () => local, apply: v => applied.push(v),
  });
  return { controller, applied, calls, busy,
    select: id => { selected=id; }, connect: () => { local=false; }, finish: v => finish(v) };
}

test('slow layout poll completes before a queued edit and cannot undo it', async () => {
  const f = fixture();
  const read = f.controller.status(peer);
  assert.deepEqual(f.busy, []);
  const edit = f.controller.set(peer,'LEFT');
  assert.deepEqual(f.calls,['read']);
  f.finish(value('RIGHT'));
  await read; await edit;
  assert.deepEqual(f.calls,['read',['set',peer,'LEFT']]);
  assert.deepEqual(f.applied,[value('RIGHT'),value('LEFT')]);
  assert.deepEqual(f.busy,[true,false]);
});

test('failed polling and edits preserve the last accepted placement for that peer', async () => {
  const f = fixture();
  let read = f.controller.status(peer);
  f.finish({edge:'LEFT',rearm:128,code:'ok'});
  await read;
  read = f.controller.status(peer);
  f.finish({edge:'INVALID',rearm:999,code:'ok'});
  await read;
  assert.deepEqual(f.applied.at(-1),{edge:'LEFT',rearm:128,code:'unavailable'});
  f.select(other);
  read = f.controller.status(other);
  f.finish({code:'unavailable'});
  await read;
  assert.deepEqual(f.applied.at(-1),{edge:null,rearm:null,code:'unavailable'});
});

test('a rejected edit cannot replace an accepted layout with native defaults', async () => {
  let next = {code:'ok',edge:'LEFT',rearm:64};
  const bridge = createLayoutBridge({LayoutStatus:async()=>next, LayoutSet:async()=>({code:'rejected',edge:'RIGHT',rearm:32}), LayoutRearm:async()=>{throw Error('private');}});
  const applied = [];
  const controller = createLayoutController(bridge,createOperationGate(()=>{}),{currentPeer:()=>peer,canChange:()=>true,apply:v=>applied.push(v)});
  await controller.status(peer);
  await controller.set(peer,'RIGHT');
  assert.deepEqual(applied.at(-1),{edge:'LEFT',rearm:64,code:'rejected'});
  await controller.rearm(peer,128);
  assert.deepEqual(applied.at(-1),{edge:'LEFT',rearm:64,code:'unavailable'});
  await controller.status(peer);
  assert.deepEqual(applied.at(-1),next);
});

test('changing the selected peer discards the old poll and queued edit', async () => {
  const f = fixture();
  const read = f.controller.status(peer);
  const edit = f.controller.rearm(peer,128);
  f.select(other);
  f.finish(value('LEFT'));
  await read; await edit;
  assert.deepEqual(f.applied,[]);
  assert.deepEqual(f.calls,['read']);
});

test('a queued layout edit rechecks whether the agent connected meanwhile', async () => {
  const f = fixture();
  const read = f.controller.status(peer);
  const edit = f.controller.set(peer,'LEFT');
  f.connect(); f.finish(value('RIGHT'));
  await read; await edit;
  assert.deepEqual(f.calls,['read']);
  assert.deepEqual(f.applied,[value('RIGHT')]);
});

test('an unconfigured peer cannot save edge or rearm changes until its profile exists', async () => {
  let status = {code:'unconfigured'}, layout, layoutPeer;
  const writes = [];
  const bridge = createLayoutBridge({
    LayoutStatus: async () => status,
    LayoutSet: async (id, edge) => { writes.push(['edge', id]); return value(edge); },
    LayoutRearm: async (id, rearm) => { writes.push(['rearm', id]); return {...value('LEFT'), rearm}; },
  });
  const controller = createLayoutController(bridge, createOperationGate(() => {}), {
    currentPeer: () => peer,
    canChange: () => hasSavedLayout(layout, layoutPeer, peer),
    apply: (next, id) => { layout = next; layoutPeer = id; },
  });

  await controller.status(peer);
  assert.equal(layout.code, 'unconfigured');
  await controller.set(peer, 'LEFT');
  await controller.rearm(peer, 64);
  assert.deepEqual(writes, []);

  status = value('RIGHT');
  await controller.status(peer);
  assert.equal(hasSavedLayout(layout, layoutPeer, other), false);
  await controller.set(peer, 'LEFT');
  await controller.rearm(peer, 64);
  assert.deepEqual(writes, [['edge', peer], ['rearm', peer]]);
  assert.deepEqual(layout, {edge:'LEFT', rearm:64, code:'ok'});
});
