import test from 'node:test';
import assert from 'node:assert/strict';
import { recoveryView, recoveryEvents, recoveryAdvice } from './recovery-progress.js';

const start=50000;
const sample=(now, event={}, progress={}) => ({at:now,value:{
  link:event.finished ? 'CONNECTED' : 'RECONNECTING',
  progress:{restored:!!event.finished,events:[{started:start,attempts:3,reason:'reconnect_acquire_network_refused',...event}],...progress}
}});

test('short interruptions stay quiet and completed notices expire',()=>{
  const view=(ms,duration)=>recoveryView(sample(start+ms,{finished:start+duration}),'CONNECTED',start+ms);
  assert.equal(view(2100,1999),undefined);
  assert.equal(view(9999,2000).seconds,2);
  assert.equal(view(10000,2000),undefined);
  assert.equal(recoveryView(sample(start+1999),'RECONNECTING',start+1999),undefined);
});

test('only fresh pending backoff enables retry and timeouts show actionable advice',()=>{
  const now=start+14999;
  const s=sample(now,{}, {next:now+1100,canRetry:true});
  const read=ms=>recoveryView(s,'RECONNECTING',now+ms);
  assert.equal(read(0).wait,2);
  assert.equal(read(0).prolonged,false);
  assert.equal(read(1).prolonged,true);
  assert.equal(read(1).advice,'rc_refused');
  assert.equal(read(1).canRetry,true);
  assert.equal(read(1100).canRetry,false);
  assert.equal(read(3501),undefined);
  assert.equal(recoveryView(s,'CONNECTED',now),undefined);
  assert.equal(recoveryAdvice('reconnect_heartbeat_timeout'),'rc_timeout');
  assert.equal(recoveryAdvice('reconnect_acquire_tls_untrusted'),'rc_identity');
});

test('history rejects malformed timestamps and never renders raw reason text',()=>{
  const p=sample(start, {reason:'private detail'}).value.progress;
  p.events.push({started:start+1,attempts:1},null,{started:start,attempts:2,finished:start-1});
  const events=recoveryEvents(p,start);
  assert.equal(events.length,1);
  assert.equal(events[0].advice,'rc_failed');
  assert.equal(JSON.stringify(events).includes('private detail'),false);
  const now=start+3000;
  assert.equal(recoveryView(sample(now,{finished:now,stopped:true}),'CONNECTED',now),undefined);
});

test('recovery separates search, authentication and save failure without showing raw codes',()=>{
  const now=start+3000;
  const read=(reason,progress={})=>recoveryView(sample(now,{reason},progress),'RECONNECTING',now);
  assert.equal(read('reconnect_acquire_network_timeout',{searching:true}).searching,true);
  assert.equal(read('address_authenticating').verifying,true);
  assert.equal(read('address_authenticating',{next:now+1000}).verifying,false);
  const rejected=read('address_auth_failed');
  assert.equal(rejected.urgent,true);
  assert.equal(rejected.advice,'rc_identity');
  const save=read('address_save_failed',{next:now+2000,canRetry:true});
  assert.equal(save.advice,'address_save_failed');
  assert.equal(save.urgent,true);
  assert.equal(save.canRetry,true);
  assert.equal(read('address_discovery_exhausted').advice,'address_discovery_exhausted');
  assert.equal(read('address_unknown').advice,'rc_failed');
});
