import assert from 'node:assert/strict';
import test from 'node:test';
import { matchingOverlap, overlapNotice, parseEdgeProfile, validOverlap } from './edge-overlap.js';
import { createLayoutBridge } from './layout-bridge.js';

const partial = {local:{start:12,end:70}, remote:{start:35,end:95}};
const peer = {platform:'ubuntu',overlapAvailable:true,edgeProfile:'LEFT:35:95:12:70'};

test('notice distinguishes saved match, reversed edge, mismatched ranges, missing data, and legacy', () => {
  assert.deepEqual(matchingOverlap('RIGHT', peer), partial);
  assert.equal(overlapNotice('RIGHT', partial, peer), '');
  assert.equal(overlapNotice('BOTTOM', partial, peer), 'overlap_mismatch');
  assert.equal(overlapNotice('RIGHT', partial, {...peer,edgeProfile:'LEFT:35:96:12:70'}), 'overlap_mismatch');
  assert.equal(overlapNotice('RIGHT', null, peer), 'overlap_mismatch');
  assert.equal(overlapNotice('RIGHT', partial, {platform:'ubuntu'}), 'overlap_peer_unsupported');
  assert.equal(overlapNotice('RIGHT', partial, {}), 'overlap_waiting_peer');
  assert.equal(overlapNotice('RIGHT', null, {platform:'ubuntu'}), '');
  assert.equal(parseEdgeProfile('LEFT:00:40:35:95'), null);
  assert.equal(parseEdgeProfile('LEFT:12:70:35:99'), null);
});

test('bridge validates percentages and passes only the four edited values or the full-edge reset', async () => {
  const fingerprint = 'a'.repeat(64);
  const calls = [];
  const bridge = createLayoutBridge({
    LayoutStatus: () => ({code:'ok',edge:'RIGHT',rearm:32,overlapAvailable:true,overlap:partial}),
    LayoutSet() {},
    LayoutRearm() {},
    LayoutOverlap(...args) {
      calls.push(args);
      return {code:'ok',edge:'RIGHT',rearm:32,overlapAvailable:true,...(args[1] ? {overlap:partial}: {})};
    },
  });
  assert.equal((await bridge.status(fingerprint)).overlapAvailable, true);
  assert.deepEqual((await bridge.overlap(fingerprint,partial)).overlap, partial);
  assert.equal((await bridge.overlap(fingerprint,null)).overlap, undefined);
  assert.equal(validOverlap({local:{start:3,end:7},remote:partial.remote}), false);
  assert.equal((await bridge.overlap(fingerprint,{local:{start:3,end:7},remote:partial.remote})).code, 'invalid_peer');
  assert.deepEqual(calls, [[fingerprint,12,70,35,95],[fingerprint,0,0,0,0]]);
});
