import test from 'node:test';
import assert from 'node:assert/strict';
import { nativeCatalogs } from './native-i18n.js';
import { desktopUpdate, updateState } from './update-overview.js';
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
