import test from 'node:test';
import assert from 'node:assert/strict';
import { boundaryHint, readBoundary } from './boundary-check.js';
import { createLayoutBridge } from './layout-bridge.js';
import { screenBoundaryPoint } from './edge-overlap.js';
import { nativeCatalogs } from './native-i18n.js';

test('layout reads preserve agent decisions only for a fresh, online peer', async () => {
  const now = 1_000_000, id = 'a'.repeat(64);
  const peer = {online:true};
  const reply = {code:'ok',edge:'LEFT',rearm:32};
  const bridge = createLayoutBridge({LayoutStatus:()=>reply,LayoutSet:()=>reply,LayoutRearm:()=>reply});
  for (const reason of ['prepared','second_push','legacy','direction','overlap','windows_wait','permission','busy']) {
    reply.boundary = {reason, expires:now+6000, extra:'unused'};
    const layout = await bridge.status(id);
    assert.deepEqual(layout.boundary,{reason,expires:now+6000});
    assert.equal(boundaryHint(layout,peer,now),reason);
    assert.equal(boundaryHint(layout,peer,now+6000),'unknown');
    assert.equal(boundaryHint(layout,peer,now-1),'unknown');
    assert.equal(boundaryHint(layout,{online:false},now),'offline');
    assert.equal(boundaryHint(layout,undefined,now),'unknown');
    assert.equal(boundaryHint({...layout,code:'unavailable'},peer,now),'unknown');
    assert.equal((await bridge.set(id,'LEFT')).boundary,undefined);
    for (const catalog of Object.values(nativeCatalogs)) assert.ok(catalog['boundary_'+reason]);
  }
  assert.equal(boundaryHint({...reply,boundary:readBoundary({reason:'offline'})},peer,now),'offline');
  for (const value of [undefined,{}, {reason:'prepared'}, {reason:'other',expires:now+1}]) {
    reply.boundary = value;
    assert.equal(boundaryHint(await bridge.status(id),peer,now),'unknown');
  }
});

test('the preview uses post-rotation desktop coordinates at both ends and the midpoint without rescaling',()=>{
  const span={start:10,end:90};
  for (const screen of [
    {width:1920,height:1080,scale:1000,rotation:0},
    {width:1080,height:1920,scale:1500,rotation:90},
    {width:1080,height:1920,scale:1250,rotation:270},
    {width:1920,height:1080,scale:2000,rotation:180},
  ]) {
    for (const edge of ['LEFT','RIGHT','TOP','BOTTOM']) {
      const extent=['LEFT','RIGHT'].includes(edge)?screen.height:screen.width;
      const expected=extent===1920?[192,960,1727]:[108,540,971];
      assert.deepEqual([0,50,100].map(p=>screenBoundaryPoint(edge,span,p,screen).position),expected);
      assert.deepEqual(screenBoundaryPoint(edge,span,50,undefined),{percent:50});
    }
  }
});
