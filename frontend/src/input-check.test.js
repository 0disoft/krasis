import test from 'node:test';
import assert from 'node:assert/strict';
import {arrow} from './input-check.js';

test('only an uninterrupted press, repeat and release completes the arrow check', () => {
  const press = {key:'ArrowRight',type:'keydown',repeat:false,preventDefault(){}};
  const repeat = {...press,repeat:true};
  const release = {...press,type:'keyup'};
  const initial = {click:true};
  assert.equal(arrow(initial,{key:'x'}),initial);
  assert.equal(arrow(initial,repeat),initial);
  assert.equal(arrow(initial,release),initial);
  const held = arrow(initial,press);
  assert.equal(arrow(held,release).release,false);
  const repeated = arrow(held,repeat);
  assert.equal(repeated.release,false);
  const complete = arrow(repeated,release);
  assert.deepEqual(complete,{click:true,held:false,repeat:true,release:true});
  assert.deepEqual(arrow(complete,press),held);
});
