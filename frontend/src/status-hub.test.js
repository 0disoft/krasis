import test from 'node:test';
import assert from 'node:assert/strict';
import { setImmediate as drain } from 'node:timers/promises';
import { createStatusHub } from './status-hub.js';
import { createFileController } from './file-controller.js';
import { createDiagnosticsController } from './diagnostics-controller.js';
import { createReplacementController } from './update-controller.js';
import { auxiliaryCadence, workspaceCadence } from './workspace-poll.js';

test('mounted consumers share a read and its fresh snapshot; disposal excludes late results', async () => {
  let now = 0, calls = 0;
  const hub = createStatusHub(() => now);
  const reads = [], first = Promise.withResolvers();
  const subscriber = id => ({
    interval:()=>1500, read:()=> ++calls === 1 ? first.promise : calls,
    apply:value=>reads.push([id,value]),
  });
  const stop = hub.subscribe('package', subscriber('a'));
  hub.subscribe('package', subscriber('b'));
  await drain();
  stop();
  first.resolve(1);
  await drain();
  assert.deepEqual(reads,[['b',1]]);
  now = 1499;
  hub.subscribe('package', subscriber('c'));
  hub.tick(false);
  assert.equal(calls,1);
  assert.deepEqual(reads.at(-1),['c',1]);
  now = 1500;
  hub.tick(false);
  await drain();
  assert.equal(calls,2);
  assert.deepEqual(reads.slice(-2),[['b',2],['c',2]]);
  hub.dispose();
  hub.tick(true);
  await drain();
  assert.equal(calls,2);
});

test('bursts invalidate one pending read without refreshing other panels',async()=>{
  const hub = createStatusHub();
  const pending = Promise.withResolvers(), events=[];
  let calls=0, unrelated=0;
  hub.subscribe('release',{interval:()=>1500, read:()=>++calls===1?pending.promise:'ready',apply:v=>events.push(v)});
  hub.subscribe('other',{interval:()=>1000,read:()=>++unrelated});
  await drain();
  hub.invalidate('release');
  hub.invalidate('release');
  pending.resolve('stale');
  await drain();
  assert.equal(calls,2);
  assert.equal(unrelated,1);
  assert.deepEqual(events,['ready']);
});

test('failed reads recover on the next tick and do not block other features',async()=>{
  const hub = createStatusHub();
  const values=[];
  let n=0;
  hub.subscribe('release',{interval:()=>1000,read:()=>{if (!n++) throw Error();return 9;},apply:v=>values.push(v),failed:()=>values.push('failed')});
  hub.subscribe('file',{interval:()=>1000,read:()=>new Promise(()=>{})});
  await drain();
  hub.tick(true);
  await drain();
  assert.deepEqual(values,['failed',9]);
});

test('file action invalidates a delayed summary and schedules detailed history once',async()=>{
  const reading=Promise.withResolvers(), requests=[];
  let open=false;
  const bridge={status:history=>{
    requests.push(history);
    return history ? {code:'ok',transfers:{history:['new']}} : reading.promise;
  },send:async()=>({code:'queued',transfers:{queue:['a']}})};
  const view={busy:'',result:{code:'',transfers:{history:['prior']}}};
  const files=createFileController({bridge:()=>bridge,active:()=>true,detailed:()=>open,hasPeers:()=>true,view});
  const slow=files.refresh();
  open=true;
  await files.refresh(true);
  assert.equal(await files.run('send','a'),'queued');
  assert.deepEqual(view.result.transfers.history,['prior']);
  reading.resolve({code:'unavailable'});
  await slow;
  assert.deepEqual(requests,[false,true]);
  assert.equal(view.unavailable,false);
  assert.deepEqual(view.result,{code:'queued',transfers:{history:['new']}});
});

test('diagnostics click survives a pending poll while update retry supersedes its own poll',async()=>{
  const pending=Promise.withResolvers();
  const diag={}, replacement={value:{canRetry:true}};
  const run=createDiagnosticsController({active:()=>true,view:diag,bridge:()=>({
    status:()=>pending.promise,collect:async()=>({code:'queued'}),
  })});
  const update=createReplacementController({active:()=>true,view:replacement,bridge:()=>({
    status:()=>pending.promise,retry:async()=>({state:'APPLIED'}),
  })});
  const slow=[run('status',true),run('collect'),update.refresh()];
  await update.retry();
  assert.equal(replacement.value.state,'APPLIED');
  pending.resolve({code:'ok'});
  await Promise.all(slow);
  assert.equal(replacement.value.state,'APPLIED');
  assert.equal(diag.notice,'diag_queued');
  assert.equal(diag.busy,false);
});

test('only hidden stable views defer secondary reads, never a pending switch or transfer',()=>{
  const quiet={idle:true,hidden:true};
  assert.equal(auxiliaryCadence(quiet).files,15000);
  assert.equal(auxiliaryCadence({...quiet,hidden:false}).files,4000);
  const active=auxiliaryCadence({...quiet,filesOpen:true,replacing:true,copying:true,shelfOpen:true});
  for(const key of ['files','replacement','offers','clipboard']) assert.equal(active[key],1500);
  const moving=workspaceCadence('RECONNECTING',false,false,true);
  assert.equal(moving.connection,250);
  assert.equal(auxiliaryCadence({...moving,hidden:true}).clipboard,1500);
});

for (const outcome of ['success', 'unavailable', 'rejection']) {
  test('late file summary cannot undo acceptance before history arrives: ' + outcome, async () => {
    const summary = Promise.withResolvers();
    const history = Promise.withResolvers();
    const requests = [];
    const offer = {peer:'a'.repeat(64), id:'b'.repeat(32), state:'WAITING'};
    const accepted = {...offer, state:'ACCEPTED'};
    const prior = [{...offer, id:'c'.repeat(32), state:'COMPLETED'}];
    const view = {busy:'', unavailable:false, result:{code:'ok', transfers:{incoming:[offer], history:prior}}};
    let open = false;
    const bridge = {
      status(detailed) {
        requests.push(detailed);
        return detailed ? history.promise : summary.promise;
      },
      accept: async (peer, id) => ({code:'ok', transfers:{incoming:[{peer, id, state:'ACCEPTED'}]}}),
    };
    const files = createFileController({bridge:()=>bridge, active:()=>true, detailed:()=>open, hasPeers:()=>true, view});
    const pending = files.refresh();
    open = true;
    await files.refresh(true);
    assert.equal(await files.run('accept', offer.peer, offer.id), 'ok');
    if (outcome === 'rejection') summary.reject(new Error('old request failed'));
    else if (outcome === 'unavailable') summary.resolve({code:'unavailable'});
    else summary.resolve({code:'ok', transfers:{incoming:[offer]}});
    await drain();
    assert.deepEqual(requests, [false, true]);
    assert.equal(view.unavailable, false);
    assert.deepEqual(view.result.transfers.incoming, [accepted]);
    assert.deepEqual(view.result.transfers.history, prior);

    const completed = {...offer, state:'COMPLETED'};
    history.resolve({code:'ok', transfers:{incoming:[], history:[completed, ...prior]}});
    await pending;
    assert.deepEqual(view.result.transfers, {incoming:[], history:[completed, ...prior]});
    assert.deepEqual(requests, [false, true]);
  });
}
