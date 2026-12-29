import test from 'node:test';
import assert from 'node:assert/strict';
import { retryGroups, selectedRetries } from './file-retry.js';
import { createFileController } from './file-controller.js';
import { fileBridge } from './workspace-services.js';

const peers = ['a','b','c'].map(c => ({fingerprint:c.repeat(64),alias:c,deviceFiles:true}));
function queueFixture() {
  const [first,...others] = peers.map((peer,i)=>({
    id:String(i+1).repeat(32), peer:peer.fingerprint,
    items:Array.from({length:10},(_,j)=>({
      id:(100+i*10+j).toString(16).padStart(32,'0'), name:j+'.txt', bytes:20,
      state:i===0 && j===2?'FAILED':i===2 && j===8?'EXPIRED':'COMPLETED',
    })),
  }));
  return {...first,others};
}

test('retry review pins only two out of thirty items and follows recipient rotation',()=>{
  const q=queueFixture();
  const groups=retryGroups(q,peers);
  const keys=groups.flatMap(g=>g.items.map(i=>i.key));
  assert.equal(keys.length,2);
  const targets=selectedRetries(groups,keys);
  assert.deepEqual(targets,[
    {queue:q.id,peer:q.peer,id:q.items[2].id},
    {queue:q.others[1].id,peer:q.others[1].peer,id:q.others[1].items[8].id},
  ]);
  const rotated={...q.others[1],others:[q.others[0],q]};
  assert.deepEqual(selectedRetries(retryGroups(rotated,peers),keys),[...targets].reverse());
  assert.deepEqual(selectedRetries(retryGroups(q,peers.slice(1)),keys),[targets[1]]);
  q.id='f'.repeat(32);
  assert.deepEqual(selectedRetries(retryGroups(q,peers),keys),[targets[1]]);
  q.others[1].items[8].state='ACTIVE';
  q.items[2].folder='folder';
  assert.deepEqual(retryGroups(q,peers),[]);
});

test('two clicks open one native picker, cancellation keeps the queue and refreshes status',async()=>{
  const queue=queueFixture(), picker=Promise.withResolvers(), calls=[];
  const bridge=fileBridge({ByName:(name,...args)=>{
    calls.push([name,...args]);
    return name==='DeviceFileRetrySelected'?picker.promise:{code:'ok',transfers:{queue}};
  }},'',()=> 'ko');
  const view={busy:'',result:{code:'ok',transfers:{queue}}};
  const files=createFileController({active:()=>true,detailed:()=>true,hasPeers:()=>true,bridge:()=>bridge,view});
  const [group]=retryGroups(queue,peers);
  const targets=selectedRetries([group],[group.items[0].key]);
  const first=files.run('retrySelected',targets);
  assert.equal(await files.run('retrySelected',targets),undefined);
  assert.deepEqual(calls,[['DeviceFileRetrySelected',targets,'ko']]);
  picker.resolve({code:'cancelled'});
  assert.equal((await first).code,'cancelled');
  assert.equal(view.busy,'');
  assert.deepEqual(view.result.transfers.queue,queue);
  assert.equal(calls[1][0],'DeviceFilesHistory');
});

test('same-name originals within a single destination require the individual picker',()=>{
  const queue=queueFixture();
  queue.items[3].name=queue.items[2].name;
  const groups=retryGroups(queue,peers);
  assert.equal(groups[0].items[0].ambiguous,true);
  assert.deepEqual(selectedRetries(groups,[groups[0].items[0].key]),[]);
});

for (const partial of [true, false]) {
  test('selected retry preserves file-specific reasons when ' + (partial ? 'one file is requeued' : 'all files are skipped'), async () => {
    const queue = queueFixture();
    const groups = retryGroups(queue, peers);
    const targets = selectedRetries(groups, groups.flatMap(group => group.items.map(item => item.key)));
    const [first, second] = targets;
    const after = structuredClone(queue);
    if (partial) {
      after.id = 'e'.repeat(32);
      Object.assign(after.items[2], {id:'f'.repeat(32), state:'QUEUED'});
    }
    const code = partial ? 'ok' : 'retry_skipped';
    const skipped = {[second.id]:'source_changed'};
    if (!partial) skipped[first.id] = 'peer_unavailable';
    const history = Promise.withResolvers();
    const calls = [];
    const bridge = fileBridge({ByName:(method, ...args) => {
      calls.push([method, ...args]);
      if (method === 'DeviceFilesHistory') return history.promise;
      return structuredClone({code, skipped, transfers:{queue:after}});
    }}, '', () => 'ko');
    const view = {busy:'', result:{code:'ok', transfers:{queue}}};
    const files = createFileController({active:()=>true, detailed:()=>true, hasPeers:()=>true, bridge:()=>bridge, view});

    const result = await files.run('retrySelected', targets);
    assert.deepEqual(result, {code, skipped});
    assert.deepEqual(view.result.transfers.queue, after);
    const remaining = retryGroups(view.result.transfers.queue, peers).flatMap(group => group.items.map(item => item.target));
    assert.deepEqual(remaining, partial ? [second] : [first, second]);
    history.resolve({code:'ok', transfers:{queue:after}});
    await history.promise;
    assert.deepEqual(calls, [['DeviceFileRetrySelected', targets, 'ko'], ['DeviceFilesHistory']]);
    assert.equal(view.result.code, code);
    assert.equal(view.busy, '');
  });
}

for (const code of ['cancelled', 'unavailable']) {
  test('empty picker response keeps transfers until a fresh status arrives: ' + code, async () => {
    const incoming = [{peer:peers[0].fingerprint, id:'a'.repeat(32), state:'WAITING'}];
    const outgoing = {peer:peers[1].fingerprint, id:'b'.repeat(32), state:'SENDING'};
    const view = {busy:'', result:{code:'ok', transfers:{incoming, outgoing}}};
    const history = Promise.withResolvers();
    const calls = [];
    const bridge = fileBridge({ByName:(method, ...args) => {
      calls.push([method, ...args]);
      return method === 'DeviceFilesHistory' ? history.promise : {code, transfers:{}};
    }}, '', () => 'ko');
    const files = createFileController({active:()=>true, detailed:()=>true, hasPeers:()=>true, bridge:()=>bridge, view});
    const [offer] = incoming;
    assert.equal(await files.run('accept', offer.peer, offer.id), code);
    assert.deepEqual(calls, [['DeviceFileAccept', offer.peer, offer.id, 'ko'], ['DeviceFilesHistory']]);
    assert.deepEqual(view.result, {code, transfers:{incoming, outgoing}});
    history.resolve({code:'ok', transfers:{}});
    await history.promise;
    assert.deepEqual(view.result.transfers, {});
  });
}
