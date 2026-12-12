import test from 'node:test';
import assert from 'node:assert/strict';
import { validPair, canMove, shortcutTarget } from './switch-layout.js';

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
