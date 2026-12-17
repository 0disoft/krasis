import test from 'node:test';
import assert from 'node:assert/strict';
import { createAppOpenBridge as buildBridge, appOpenProgress } from './app-open-bridge.js';
// Keep receipts local to a single bridge unless a test explicitly simulates reload.
function createAppOpenBridge(binding, storage, clock, options) {
  const records = new Map();
  return buildBridge(binding, storage ?? {
    getItem: key => records.get(key) ?? null,
    setItem: (key, value) => records.set(key, value),
    removeItem: key => records.delete(key),
  }, clock, options);
}

const peer='a'.repeat(64), id='b'.repeat(32);
const value={schema:'krasis.app-open/v1',peer,id,code:'pending'};
test('peer launch sends once and polls the same receipt without exposing native fields',async()=>{
  const calls=[];
  const bridge=createAppOpenBridge({PeerAppOpen:async(p,r)=>{calls.push([p,r]);return {...value,code:r?'launch_requested':'pending',path:'private'};}});
  assert.deepEqual(await bridge.open(peer),value);
  assert.deepEqual(await bridge.status(peer,id),{...value,code:'launch_requested'});
  assert.deepEqual(calls,[[peer,''],[peer,id]]);
  assert.equal((await bridge.status(peer,'')).code,'invalid_peer');
  assert.equal((await bridge.open('../path')).code,'invalid_peer');
  assert.equal(calls.length,2);
});
test('reload restores the same request and clears it only after window confirmation',async()=>{
  const values=new Map();const storage={getItem:k=>values.get(k),setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)};
  const first=createAppOpenBridge({PeerAppOpen:async()=>value},storage);
  await first.open(peer);
  let writes=0;
  const next=createAppOpenBridge({PeerAppOpen:async(p,r)=>{assert.equal(r,id);writes++;return {...value,code:'window_ready'};}},storage);
  assert.equal(next.resume(peer).id,id);
  assert.equal(next.resume('c'.repeat(64)),undefined);
  assert.equal((await next.status(peer,id)).code,'window_ready');
  assert.equal(writes,1);
  assert.equal(next.resume(peer),undefined);
});
test('lost replies are not retried and mismatched or premature success is rejected',async()=>{
  let calls=0;
  const failed=createAppOpenBridge({PeerAppOpen:async()=>{calls++;throw Error('private token');}});
  assert.equal((await failed.open(peer)).code,'outcome_unknown');
  assert.equal(calls,1);
  for(const v of [{...value,id:''},{...value,peer:'c'.repeat(64)},{...value,code:'launch_requested'},{...value,code:'private'}]){
    assert.equal((await createAppOpenBridge({PeerAppOpen:async()=>v}).open(peer)).code,'outcome_unknown');
  }
  assert.equal((await createAppOpenBridge({PeerAppOpen:async()=>({...value,id:'c'.repeat(32)})}).status(peer,id)).code,'unavailable');
});

test('launch acknowledgement becomes visible while awaiting window readiness',()=>{
  const launch={...value,code:'launch_requested'};
  assert.deepEqual(appOpenProgress(value,launch,false),{result:launch,waiting:true});
  assert.deepEqual(appOpenProgress(launch,{...value,code:'unavailable'},false),{result:launch,waiting:true});
  assert.equal(appOpenProgress(launch,{...value,code:'query_busy'},true).result.code,'window_unconfirmed');
  const rejected={...value,code:'busy'};
  assert.deepEqual(appOpenProgress(value,rejected,false),{result:rejected,waiting:false});
  const failed={...value,code:'peer_unresponsive'};
  assert.deepEqual(appOpenProgress(value,failed,false),{result:failed,waiting:false});
});

test('no-response receipt clears the saved request without sending a new launch',async()=>{
  const values=new Map();const storage={getItem:k=>values.get(k),setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)};
  const calls=[];
  const bridge=createAppOpenBridge({PeerAppOpen:async(p,r)=>{
    calls.push([p,r]);return {...value,code:r?'peer_unresponsive':'pending'};
  }},storage);
  await bridge.open(peer);
  assert.equal((await bridge.status(peer,id)).code,'peer_unresponsive');
  assert.equal(bridge.resume(peer),undefined);
  assert.deepEqual(calls,[[peer,''],[peer,id]]);
});

test('native expiry clears the old receipt before a replacement is stored',async()=>{
  const values=new Map(), key='krasis.app-open.'+peer;
  const storage={getItem:k=>values.get(k),setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)};
  const nextID='c'.repeat(32);
  let starts=0;
  const bridge=createAppOpenBridge({PeerAppOpen:async(p,r)=>{
    if (!r) starts++;
    return {...value,id:r||nextID,code:r?'expired':'pending'};
  }},storage);
  values.set(key,JSON.stringify({id,expires:Date.now()-1}));
  await bridge.status(peer,id);
  assert.equal(bridge.resume(peer),undefined);
  assert.equal(values.has(key),false);
  assert.equal((await bridge.open(peer)).id,nextID);
  assert.equal(bridge.resume(peer).id,nextID);
  await bridge.open(peer);
  assert.equal(starts,1);
});

test('wall clock changes cannot discard a live request or renew its elapsed deadline',async()=>{
  let wall=10000,elapsed=0,starts=0;
  const bridge=createAppOpenBridge({PeerAppOpen:async(p,r)=>{
    if(!r)starts++;
    return {...value,id:r||id};
  }},undefined,{wall:()=>wall,elapsed:()=>elapsed});
  await bridge.open(peer);
  wall-=1;
  assert.equal((await bridge.open(peer)).id,id);
  wall+=3600000;
  assert.equal((await bridge.open(peer)).id,id);
  assert.equal(starts,1);
  elapsed=70001;
  await bridge.status(peer,id);
  assert.equal(bridge.expired(peer,id),true);
  await bridge.open(peer);
  assert.equal(starts,1);
});

test('reloaded clock-skewed receipts are queried before starting new work',async()=>{
  for(const wall of [1,3600000]){
    const values=new Map(), key='krasis.app-open.'+peer;
    const storage={getItem:k=>values.get(k),setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)};
    values.set(key,JSON.stringify({id,expires:80000}));
    const calls=[];
    let elapsed=0;
    const bridge=createAppOpenBridge({PeerAppOpen:async(p,r)=>{calls.push(r);return {...value};}},storage,{wall:()=>wall,elapsed:()=>elapsed});
    assert.equal((await bridge.open(peer)).id,id);
    assert.deepEqual(calls,[id]);
    elapsed=70001;
    await bridge.status(peer,id);
    assert.equal(bridge.expired(peer,id),true);
  }
});

test('an explicit replacement waits for native expiry confirmation',async()=>{
  const values=new Map(), key='krasis.app-open.'+peer, nextID='c'.repeat(32);
  const storage={getItem:k=>values.get(k),setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)};
  values.set(key,JSON.stringify({id,expires:1}));
  const calls=[];
  const bridge=createAppOpenBridge({PeerAppOpen:async(p,r)=>{calls.push(r);return {...value,id:r||nextID,code:r?'expired':'pending'};}},storage);
  assert.equal((await bridge.open(peer)).id,nextID);
  assert.deepEqual(calls,[id,'']);
  assert.equal(bridge.resume(peer).id,nextID);
});

test('an old terminal response cannot erase a newer saved request',async()=>{
  const values=new Map(), key='krasis.app-open.'+peer, nextID='c'.repeat(32);
  const storage={getItem:k=>values.get(k),setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)};
  values.set(key,JSON.stringify({id:nextID,expires:Date.now()+70000}));
  const bridge=createAppOpenBridge({PeerAppOpen:async()=>({...value,code:'window_ready'})},storage);
  await bridge.status(peer,id);
  assert.equal(bridge.resume(peer).id,nextID);
});

test('a delayed peer query does not block another peer or repeat the same peer request',async()=>{
  const secondPeer='c'.repeat(64);
  let release, starts=0;
  const bridge=createAppOpenBridge({PeerAppOpen:async(p,r)=>{
    if(p===peer) await new Promise(resolve=>release=resolve);
    else starts++;
    return {...value,peer:p};
  }});
  const pending=bridge.status(peer,id);
  assert.equal((await bridge.status(peer,id)).code,'query_busy');
  assert.equal((await bridge.open(secondPeer)).code,'pending');
  assert.equal(starts,1);
  release();
  assert.equal((await pending).code,'pending');
});

test('injected transport checks both terminal codes against the exact elapsed budget',async()=>{
  for(const code of ['expired','unknown_request']) for(const at of [299,300,301]){
    let elapsed=0,resolve;
    const reply=new Promise(done=>resolve=done),calls=[];
    const values=new Map([['krasis.app-open.'+peer,JSON.stringify({id,expires:1})]]);
    const storage={getItem:k=>values.get(k),setItem:(k,v)=>values.set(k,v),removeItem:k=>values.delete(k)};
    const bridge=createAppOpenBridge(undefined,storage,{wall:()=>100000,elapsed:()=>elapsed},{
      invoke:async(p,r)=>{calls.push(r);return r?reply:{...value,id:'c'.repeat(32)};},
    });
    const pending=bridge.open(peer,{timeoutMs:300});
    elapsed=at;
    resolve({...value,code});
    await pending;
    assert.deepEqual(calls,at<300?[id,'']:[id],`${code} at ${at}ms`);
  }
});

test('pre-abort and invalid time budgets perform no transport I/O',async()=>{
  const abort=new AbortController();abort.abort();
  const bridge=createAppOpenBridge(undefined,undefined,undefined,{invoke:()=>assert.fail('unexpected I/O')});
  assert.equal((await bridge.open(peer,{signal:abort.signal})).code,'outcome_unknown');
  assert.equal((await bridge.status(peer,id,{signal:abort.signal})).code,'unavailable');
  for(const timeoutMs of [0,-1,NaN,Infinity]){
    assert.equal((await bridge.open(peer,{timeoutMs})).code,'outcome_unknown');
  }
});

test('abort preserves the fence and late launch receipt until injected I/O actually settles',async()=>{
  let resolve;const reply=new Promise(done=>resolve=done),abort=new AbortController(),calls=[];
  const bridge=createAppOpenBridge(undefined,undefined,undefined,{invoke:(p,r,signal)=>{
    calls.push(r);assert.equal(signal,abort.signal);return reply;
  }});
  const pending=bridge.open(peer,{signal:abort.signal});
  abort.abort();
  assert.equal((await bridge.status(peer,id)).code,'query_busy');
  resolve(value);
  assert.deepEqual(await pending,value);
  assert.equal(bridge.resume(peer).id,id);
  assert.equal((await bridge.open(peer)).id,id);
  assert.deepEqual(calls,['']);
});

test('injected transport failures settle safely without retrying native work',async()=>{
  for(const invoke of [()=>{throw Error('private');},async()=>{throw Error('private');}]){
    let calls=0;
    const bridge=createAppOpenBridge(undefined,undefined,undefined,{invoke:(...args)=>{calls++;return invoke(...args);}});
    assert.deepEqual(await bridge.open(peer),{...value,id:'',code:'outcome_unknown'});
    assert.deepEqual(await bridge.status(peer,id),{...value,code:'unavailable'});
    assert.equal(calls,2);
  }
});
