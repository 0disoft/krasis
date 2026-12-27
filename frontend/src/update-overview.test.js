import test from 'node:test';
import assert from 'node:assert/strict';
import { nativeCatalogs } from './native-i18n.js';
import { desktopUpdate, updateState, updateOverview } from './update-overview.js';
import { createUpdateSettingsBridge, emptyUpdateSettings } from './update-settings-bridge.js';

const peer='a'.repeat(64);
const current={app:623,installed:623,candidate:623,channel:'APT',phase:'CURRENT'};
test('update results are based on separate observations for each generation',()=>{
 assert.equal(updateState(current,623),'CURRENT');
 assert.equal(updateState(desktopUpdate({...current,phase:'APPROVAL'}),623),'APPROVAL');
 assert.equal(updateState({...current,candidate:622},623),'AHEAD');
 assert.equal(updateState({...current,candidate:624},623),'AVAILABLE');
 assert.equal(updateState({...current,installed:624},623),'MISMATCH');
 assert.equal(updateState(current,622),'MISMATCH');
 assert.equal(updateState({...current,installed:0},623),'UNKNOWN');
 assert.equal(updateState(null,623),'UNKNOWN');
 for(const phase of ['WAITING_SAFE_APPLY','WAITING_SAFE_RESTART']){
  for(const hold of ['FILES','INPUT','PEER','WAITING']){
   assert.equal(updateState({...current,phase},623,hold),hold);
   for(const lang of ['ko','en'])assert.ok(nativeCatalogs[lang]['overview_'+hold]);
  }
 }
 assert.equal(updateState({...current,phase:'FAILED'},623),'UNCONFIRMED');
 assert.equal(updateState({...current,phase:'RECONNECTING'},623),'RECONNECTING');
});
test('legacy, stale or malformed desktop hints cannot claim an update',async()=>{
 const v={...emptyUpdateSettings(peer),code:'ok',appGeneration:623,localGeneration:623,peerGeneration:623,
   localDesktop:current,peerDesktop:{...current,secret:'not projected'},peerState:'ONLINE',hold:'private'};
 const bridge=createUpdateSettingsBridge({UpdateSettings:async()=>v});
 assert.deepEqual((await bridge.status(peer)).peerDesktop,current);
 assert.equal((await bridge.status(peer)).hold,undefined);
 v.peerState='STALE';
 assert.equal((await bridge.status(peer)).peerDesktop,undefined);
 v.peerState='ONLINE';v.peerGeneration=622;
 assert.equal((await bridge.status(peer)).peerDesktop,undefined);
 for(const bad of [{app:0},{installed:-1},{candidate:'other'},{channel:'bogus'},{phase:'private'}]){
  assert.equal(desktopUpdate({...current,...bad}),null);
 }
});

test('Ubuntu and its Windows peer display the same automatic APT candidate',async()=>{
 const apt={app:653,installed:653,candidate:653,channel:'APT',phase:'CURRENT'};
 const win={...apt,channel:'PREVIEW'};
 for(const local of [true,false]){
  const v={...emptyUpdateSettings(peer),code:'ok',appGeneration:653,localGeneration:653,peerGeneration:653,
   localDesktop:local?apt:win,peerDesktop:local?win:apt,peerState:'ONLINE'};
  const bridge=createUpdateSettingsBridge({UpdateSettings:async()=>v});
  for(const [candidate,state] of [[653,'CURRENT'],[654,'AVAILABLE'],[0,'UNKNOWN'],[651,'AHEAD']]){
   apt.candidate=candidate;
   const result=await bridge.status(peer);
   const report=local?result.localDesktop:result.peerDesktop;
   assert.equal(report.candidate,candidate);
   assert.equal(updateState(report,653),state);
   assert.equal(updateState(local?result.peerDesktop:result.localDesktop,653),'CURRENT');
  }
 }
});

test('agent mode and cohort are independent of version, channel and desktop heartbeat', async () => {
 const v={...emptyUpdateSettings(peer), code:'ok', localGeneration:654, peerGeneration:654, peerState:'ONLINE',
   localWorkspace:{mode:'LEGACY',ring:'TEST'},peerWorkspace:{mode:'IDLE',ring:'OFF',private:'discard'}};
 const bridge=createUpdateSettingsBridge({UpdateSettings:async()=>v});
 const result=await bridge.status(peer);
 assert.deepEqual(result.localWorkspace,v.localWorkspace);
 assert.deepEqual(result.peerWorkspace,{mode:'IDLE',ring:'OFF'});
 v.peerState='STALE';
 assert.equal((await bridge.status(peer)).peerWorkspace,undefined);
 v.peerState='ONLINE';
 for(const value of [undefined,{mode:'IDLE',ring:'OTHER'},{mode:'OTHER',ring:'TEST'}]){
  v.peerWorkspace=value;
  assert.equal((await bridge.status(peer)).peerWorkspace,undefined);
 }
 for(const catalog of Object.values(nativeCatalogs)){
  for(const key of ['mode','support','IDLE','LEGACY','V1','TRANSITION','OFF','TEST','OPT_IN','VERIFIED']) assert.ok(catalog['rollout_'+key]);
 }
});

test('both targets require fresh replacement agents and the selected connection',async()=>{
 const now=1700000000000;
 const v={...emptyUpdateSettings(peer),code:'ok',appGeneration:686,localGeneration:686,peerGeneration:687,peerState:'ONLINE',
  localDesktop:{app:686,installed:686,candidate:686,channel:'APT',phase:'CURRENT'},
  peerDesktop:{app:687,installed:687,candidate:687,channel:'PREVIEW',phase:'RECONNECTED'},
  evidence:{localAt:now-15000,peerAt:now-6000,localReconnected:true,peerReconnected:true}};
 const bridge=createUpdateSettingsBridge({UpdateSettings:async()=>v});
 const value=await bridge.status(peer);
 assert.equal(updateOverview(value,peer,now).complete,true);
 assert.equal(updateOverview(value,'b'.repeat(64),now).complete,false);
 assert.equal(updateOverview(value,peer,now+1).peer.report,null);
 for(const change of [{evidence:undefined},{peerState:'STALE'},{localGeneration:685},{peerGeneration:688},
  {evidence:{...v.evidence,peerReconnected:false}},{evidence:{...v.evidence,localReconnected:false}},
  {evidence:{...v.evidence,peerAt:now+1}},{peerDesktop:{...v.peerDesktop,candidate:688}},
  {peerDesktop:{...v.peerDesktop,installed:0}},{localDesktop:{...v.localDesktop,candidate:0}}]){
   assert.equal(updateOverview({...value,...change},peer,now).complete,false);
 }
 for(const [phase,hold,state,action] of [
  ['WAITING_SAFE_APPLY','INPUT','INPUT','idle'],['WAITING_SAFE_RESTART','FILES','FILES','files'],
  ['APPROVAL','','APPROVAL','apt'],['FAILED','','UNCONFIRMED','apt']]){
  const result=updateOverview({...value,hold,localDesktop:{...v.localDesktop,phase}},peer,now);
  assert.equal(result.complete,false);
  assert.equal(result.local.state,state);
  assert.equal(result.local.action,action);
 }
 for(const phase of ['FAILED','CANCELLED','INSTALLING','READY']){
  const result=updateOverview({...value,peerDesktop:{...v.peerDesktop,phase}},peer,now);
  assert.equal(result.complete,false);
  assert.equal(result.peer.action,'windows');
 }
});

test('completion expires independently and requires renewed reconnect evidence from that PC', async () => {
 const now = 1700000000000;
 for (const [side, other, ttl] of [['local','peer',15000], ['peer','local',6000]]) {
  const evidence = {localAt:now, peerAt:now, localReconnected:true, peerReconnected:true};
  const desktop = {app:686, installed:686, candidate:686, channel:'APT', phase:'CURRENT'};
  const bridge = createUpdateSettingsBridge({UpdateSettings:async () => ({
   ...emptyUpdateSettings(peer), code:'ok', appGeneration:686, localGeneration:686,
   peerGeneration:686, peerState:'ONLINE', localDesktop:desktop,
   peerDesktop:{...desktop, channel:'PREVIEW'}, evidence
  })});
  evidence[side+'At'] = now - ttl;
  const snapshot = await bridge.status(peer);
  const boundary = updateOverview(snapshot, peer, now);
  assert.equal(boundary.complete, true, side);
  const expired = updateOverview(snapshot, peer, now+1);
  assert.equal(expired.complete, false, side);
  assert.equal(expired[side].complete, false);
  assert.equal(expired[side].report, null);
  assert.equal(expired[side].at, 0);
  assert.equal(expired[side].state, 'UNKNOWN');
  assert.deepEqual(expired[other], boundary[other]);

  evidence[side+'At'] = now+1;
  evidence[side+'Reconnected'] = false;
  const pending = updateOverview(await bridge.status(peer), peer, now+1);
  assert.equal(pending[side].state, 'CURRENT');
  assert.equal(pending.complete, false);
  evidence[side+'Reconnected'] = true;
  assert.equal(updateOverview(await bridge.status(peer), peer, now+1).complete, true);
 }
});

test('missing channel candidates and approval prompts cannot imply completion',()=>{
 for(const channel of ['APT','PREVIEW','RELEASE','MANUAL']){
  assert.equal(updateState({...current,channel,candidate:0},623),'UNKNOWN');
 }
 for(const remote of [true,false]){
  for(const [phase,permission,other] of [
    ['WAITING_PERMISSION_LOCAL','allow',false],['WAITING_PERMISSION_PEER','allow',true],
    ['PERMISSION_EXPIRED','expired',false],['PERMISSION_EXPIRED_PEER','expired',true],
  ]){
   const result=updateOverview({peer,peerState:'ONLINE',code:'ok',
     [remote?'peerDesktop':'localDesktop']:{...current,phase}},peer,100);
   assert.equal(result[remote!==other?'peer':'local'].permission,permission);
   assert.equal(result[remote!==other?'local':'peer'].permission,undefined);
   assert.equal(result.complete,false);
  }
 }
 const waiting={peer,peerState:'ONLINE',code:'ok',localDesktop:{...current,phase:'WAITING_PERMISSION_PEER'}};
 assert.equal(updateOverview(waiting,'',100,peer).peer.permission,'allow');
 for(const other of ['', 'b'.repeat(64)]){
  assert.equal(updateOverview(waiting,'',100,other).peer.permission,undefined);
 }
});
