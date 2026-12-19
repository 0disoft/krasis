import test from 'node:test';
import assert from 'node:assert/strict';
import { validPair, canMove, shortcutTarget, manualRoutes, routePreview, samePlacement } from './switch-layout.js';

const peers = [{fingerprint:'a',online:true},{fingerprint:'b',online:false}];
const a = {code:'ok',edge:'LEFT',verticalAvailable:true};
const b = {code:'ok',edge:'TOP'};

test('two saved, distinct paired edges only',()=>{
  assert.ok(validPair(['a','b'],{a,b},peers));
  assert.ok(!validPair(['a','a'],{a,b},peers));
  assert.ok(!validPair(['a','b'],{a,b:a},peers));
  assert.ok(!validPair(['a','b'],{a,b},peers.slice(1)));
  assert.ok(!validPair(['a','b'],{a,b:{...b,code:'unavailable'}},peers));
  assert.ok(!canMove(a,b,'TOP'));
  assert.ok(!canMove(a,b,'LEFT'));
  assert.ok(!canMove(b,a,'BOTTOM'));
  assert.ok(canMove(a,b,'BOTTOM'));
  assert.ok(canMove(b,a,'RIGHT'));
});

test('shortcuts match current peers by fingerprint and require an online target',()=>{
  const keys={1:'a',2:'b'};
  assert.equal(shortcutTarget('a',peers,keys),peers[0]);
  assert.equal(shortcutTarget('LOCAL',peers,keys),'LOCAL');
  assert.equal(shortcutTarget('LOCAL',peers,{}),null);
  assert.equal(shortcutTarget('b',peers,keys),null);
  assert.equal(shortcutTarget('a',peers,{2:'b'}),null);
  assert.equal(shortcutTarget('a',[],keys),null);
  assert.equal(shortcutTarget('a',[{...peers[0],inputConnected:true}],keys),null);
});

test('four-PC manual routes keep same-edge devices distinct and only one input owner', () => {
  const devices = [{fingerprint:'a',online:true,inputConnected:true},
    {fingerprint:'b',online:true},{fingerprint:'c',online:false}];
  const bindings = {1:'c',2:'b'};
  const routes = manualRoutes(devices,{a,b:a,c:b},bindings);
  assert.deepEqual(routes.map(r => [r.edge, r.key, r.selectable]),
    [['LEFT',undefined,false],['LEFT','2',true],['TOP','1',false]]);
  assert.equal(manualRoutes(devices,{},bindings).some(r => r.selectable),false);
  assert.equal(manualRoutes(devices.slice(1),{a},bindings).some(r=>r.key==='1' && r.selectable),false);
});

test('four-PC preview requires three distinct peers and edges',()=>{
  const ids=['a','b','c'], all=ids.map(fingerprint=>({fingerprint}));
  const layouts={a,b,c:{code:'ok',edge:'RIGHT'}};
  assert.ok(validPair(ids,layouts,all));
  assert.ok(!validPair(ids,{...layouts,c:b},all));
  assert.ok(!validPair(ids,layouts,peers));
  assert.ok(!validPair([...ids,'d'],layouts,all));
});

test('layout preview shows both endpoint spans, collisions and a proposed move without changing saved edges',()=>{
  const overlap = {local:{start:15,end:85},remote:{start:20,end:90}};
  const layouts = {a:{...a,overlap},b:a};
  assert.ok(routePreview(['a','b'],layouts).every(route=>route.conflict));
  const routes = routePreview(['a','b'],layouts,{id:'a',edge:'BOTTOM'});
  assert.deepEqual(routes[0],{id:'a',edge:'BOTTOM',entry:'TOP',exitSpan:'15–85%',entrySpan:'20–90%',conflict:false});
  assert.equal(routes[1].entry,'RIGHT');
  assert.equal(layouts.a.edge,'LEFT');
  assert.equal(samePlacement(layouts.a,structuredClone(layouts.a)),true);
  const fresh = structuredClone(layouts.a);
  fresh.overlap.remote.end--;
  assert.equal(samePlacement(layouts.a,fresh),false);
  assert.equal(samePlacement(layouts.a,{...layouts.a,edge:'TOP'}),false);
});
