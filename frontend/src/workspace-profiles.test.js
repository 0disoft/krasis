import test from 'node:test';
import assert from 'node:assert/strict';
import { workspaceInputDefault, workspaceTargets } from './workspace-profiles.js';

test('a workspace profile defaults only to a paired local input target', () => {
  const a = {fingerprint: 'laptop'};
  const b = {fingerprint: 'desktop'};
  const local = {code: 'ok', state: 'LOCAL', peers: [a, b]};
  const home = {inputPeer: a.fingerprint, filePeer: b.fingerprint};
  const study = {inputPeer: 'other laptop', filePeer: ''};
  const profiles = {active: 'HOME', home, study};

  assert.equal(workspaceInputDefault(local, profiles), a.fingerprint);
  assert.equal(workspaceTargets(profiles).filePeer, b.fingerprint);
  assert.equal(workspaceInputDefault({...local, peers: [b]}, profiles), '');
  assert.equal(workspaceInputDefault(local, {...profiles, active: 'STUDY'}), '');
  assert.equal(workspaceTargets({...profiles, active: 'ALL'}), undefined);
  assert.equal(workspaceInputDefault({...local, code: 'unavailable'}, profiles), undefined);
  for (const state of ['CONNECTING', 'CONNECTED', 'RECONNECTING', 'RECOVERY_REQUIRED']) {
    assert.equal(workspaceInputDefault({...local, state}, profiles), undefined);
  }
});

import { visibleWorkspaceIds, workspaceName, recommendWorkspace, deviceName } from './workspace-profiles.js';

test('only a unique highest count of authenticated online members suggests a change', () => {
  const profiles = {active:'ALL', spaces:{
    HOME:{members:{a:'',b:''}}, STUDY:{members:{a:'',c:''}}, custom:{members:{d:''}}
  }};
  const online = fingerprint => ({fingerprint, online:true});
  assert.equal(recommendWorkspace(profiles,[online('a'),{fingerprint:'b',lastSeenMillis:11}]),'');
  assert.equal(recommendWorkspace(profiles,[online('d'),online('d'),online('a')]),'');
  assert.equal(recommendWorkspace(profiles,[online('a'),online('b'),online('d')]),'HOME');
  assert.equal(recommendWorkspace(profiles,[online('d')]),'custom');
  assert.equal(recommendWorkspace(profiles,[{fingerprint:'d',inputConnected:true}]),'');
  assert.equal(profiles.active,'ALL');
  assert.equal(recommendWorkspace({...profiles,active:'HOME'},[online('b')]),'');
});

test('workspace labels stay local and targets follow the fingerprint only',()=>{
  const p={active:'abc',spaces:{abc:{name:'작업실',members:{a:'Left'},targets:{inputPeer:'a',filePeer:'b'}}}};
  const peer={alias:'Host',fingerprint:'a'};
  assert.equal(workspaceName(p,p.active,String),'작업실');
  assert.equal(deviceName(peer,p),'Left · Host');
  assert.equal(deviceName(peer,{...p,active:'ALL'}),'Host');
  assert.equal(workspaceInputDefault({code:'ok',state:'LOCAL',peers:[peer]},p),'a');
  assert.equal(workspaceInputDefault({code:'ok',state:'CONNECTED',peers:[peer]},p),undefined);
  assert.equal(workspaceTargets(p).filePeer,'b');
  assert.equal(peer.alias,'Host');
});

test('empty compatibility slots stay hidden without losing saved defaults or labels', () => {
  const empty = {name:'', members:{}, targets:{inputPeer:'',filePeer:''}};
  const profiles = {active:'ALL',spaces:{HOME:empty,STUDY:empty}};
  assert.deepEqual(visibleWorkspaceIds(profiles), ['ALL']);
  const configured = {active:'HOME',spaces:{HOME:{...empty,members:{a:''},targets:{inputPeer:'a'}},STUDY:empty,custom:{...empty,name:'Team'}}};
  assert.deepEqual(visibleWorkspaceIds(configured), ['ALL','HOME','custom']);
  assert.equal(workspaceName(configured,'HOME',String),'workspace_legacy_one');
  assert.equal(workspaceName(configured,'custom',String),'Team');
  assert.equal(workspaceTargets(configured).inputPeer,'a');
  assert.deepEqual(visibleWorkspaceIds({...profiles,active:'STUDY'}), ['ALL','STUDY']);
});

import { contextualWorkspace, rememberWorkspace, recommendationMemory } from './workspace-profiles.js';
test('explicit display preference breaks only an online tie and respects dismissal, active choice and expiry', () => {
  const profiles = {active:'ALL',spaces:{HOME:{members:{a:''}},STUDY:{members:{b:''}},office:{members:{c:''}}}};
  const peers = ['a','b','c'].map(fingerprint => ({fingerprint,online:true}));
  let data;
  const storage = {getItem:()=>data,setItem:(_,v)=>data=v};
  rememberWorkspace('screen','HOME',false,100,storage);
  const history = recommendationMemory('screen',101,storage);
  assert.equal(contextualWorkspace(profiles,peers,history),'HOME');
  assert.equal(contextualWorkspace({...profiles,active:'office'},peers,history),'');
  assert.equal(contextualWorkspace(profiles,peers.slice(1),history),'');
  assert.deepEqual(recommendationMemory('other',101,storage),[]);
  assert.deepEqual(recommendationMemory('screen',100+30*86400000,storage),[]);
  rememberWorkspace('screen','HOME',true,101,storage);
  assert.equal(contextualWorkspace(profiles,peers.slice(0,1),recommendationMemory('screen',102,storage)),'');
  assert.deepEqual(recommendationMemory('screen',101+86400000,storage),[]);
  assert.deepEqual(recommendationMemory('screen',99,storage),[]);
});
