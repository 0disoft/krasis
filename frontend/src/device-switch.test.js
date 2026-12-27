import test from 'node:test';
import assert from 'node:assert/strict';
import {beginReturn,observeReturn,destinationCards} from './device-switch.js';
import {largeSupport} from './device-compatibility.js';

const from = {alias:'One',fingerprint:'a'.repeat(64),online:true};
const to = {alias:'Two',fingerprint:'b'.repeat(64),online:true};
const third = {alias:'Three',fingerprint:'c'.repeat(64),online:true};
const connected = p => ({code:'ok',state:'CONNECTED',peerAlias:p.alias,
  peers:[from,to,third].map(x=>({...x,inputConnected:x===p}))});
const plan = beginReturn(connected(from),to.fingerprint);
const status = (phase,reason='') => ({state:phase,code:'ok',peers:[from,to,third],
  inputSwitch:{phase,target:to.fingerprint,reason}});

test('a confirmed switch enables return only for the intended session',()=>{
  assert.equal(beginReturn(status('LOCAL'),to.fingerprint),null);
  assert.equal(beginReturn(connected(from),from.fingerprint),null);
  assert.deepEqual(observeReturn(plan,status('CONNECTING')),{pending:plan});
  assert.deepEqual(observeReturn(plan,connected(to)),{back:from.fingerprint});
  assert.deepEqual(observeReturn(plan,connected(third)),{});
});

test('only completed local cleanup can trigger one return to the exact previous peer',()=>{
  for (const reason of ['connection_timeout','connection_unavailable']) {
    const local = status('LOCAL',reason);
    assert.deepEqual(observeReturn(plan,{...local,state:'DISCONNECTING',inputSwitch:{...local.inputSwitch,phase:'STOPPING'}}),{pending:plan});
    const result = observeReturn(plan,local);
    assert.deepEqual(result,{restore:from});
    assert.deepEqual(observeReturn(result.pending,local),{});
    assert.equal(beginReturn(local,from.fingerprint),null);
    for (const peer of [{...from,online:false},{...from,alias:'Changed'},third]) {
      assert.deepEqual(observeReturn(plan,{...local,peers:[peer,to]}),{});
    }
    assert.deepEqual(observeReturn(plan,{...local,inputSwitch:{...local.inputSwitch,target:third.fingerprint}}),{});
  }
});

test('cancel, approval expiry, release failure or uncertain session never reconnect',()=>{
  for (const reason of ['cancelled','local_permission_expired','peer_permission_expired','target_changed','release_failed','session_failed','']) {
    assert.deepEqual(observeReturn(plan,status('LOCAL',reason)),{});
  }
  assert.deepEqual(observeReturn(plan,status('RECOVERY_REQUIRED','release_failed')),{});
  assert.deepEqual(observeReturn(plan,{...status('LOCAL','connection_timeout'),code:'unavailable'}),{});
});

test('large file support requires a current negotiated report',()=>{
  const report={schema:'krasis.features/v1',files:'supported',large:true};
  const t=k=>k;
  assert.equal(largeSupport(true,report,t),'cap_yes');
  assert.equal(largeSupport(false,report,t),'ws_unknown');
  assert.equal(largeSupport(true,{...report,large:false},t),'cap_no');
  assert.equal(largeSupport(true,{...report,files:'peer_update'},t),'feature_peer_update');
  assert.equal(largeSupport(true,{...report,files:'not_advertised'},t),'ws_unknown');
});

test('destination cards follow actual ownership even when the toolbar still selects the previous peer',()=>{
  const peers = connected(to).peers;
  const available = destinationCards(peers,from.fingerprint,third.fingerprint);
  assert.deepEqual(available.map(p=>p.fingerprint),[third.fingerprint,from.fingerprint]);
  assert.deepEqual(destinationCards([from,to],from.fingerprint,''),[to]);
  assert.deepEqual(peers,connected(to).peers);
});

test('a conflicting session identity cannot arm or confirm a return',()=>{
  assert.equal(beginReturn({...connected(from),activeFingerprint:third.fingerprint},to.fingerprint),null);
  assert.deepEqual(observeReturn(plan,{...connected(to),activeFingerprint:third.fingerprint}),{});
});
