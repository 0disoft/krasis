import assert from 'node:assert/strict';
import test from 'node:test';
import { boundaryPoint, overlapNotice, parseEdgeProfile, peerOverlapSuggestion, validOverlap } from './edge-overlap.js';
import { createLayoutBridge } from './layout-bridge.js';

const partial = {local:{start:12,end:70}, remote:{start:35,end:95}};
const peer = {platform:'ubuntu',overlapAvailable:true,edgeProfile:'LEFT:35:95:12:70'};

test('peer suggestion reverses the position and ranges for each supported edge', () => {
  for (const [remote, local] of [['LEFT','RIGHT'], ['RIGHT','LEFT'], ['TOP','BOTTOM'], ['BOTTOM','TOP']]) {
    assert.deepEqual(peerOverlapSuggestion({...peer, edgeProfile:`${remote}:35:95:12:70`}), {edge:local, overlap:partial});
  }
  assert.equal(peerOverlapSuggestion({...peer, overlapAvailable:false}), null);
  assert.equal(peerOverlapSuggestion({...peer, edgeProfile:'LEFT:35:96:3:7'}), null);
  assert.equal(peerOverlapSuggestion(undefined), null);
});

test('notice distinguishes mismatched directions and ranges from missing or unsupported peer data', () => {
  assert.equal(overlapNotice('RIGHT', partial, peer), '');
  assert.equal(overlapNotice('BOTTOM', partial, peer), 'overlap_direction_mismatch');
  assert.equal(overlapNotice('LEFT', null, peer), 'overlap_direction_mismatch');
  assert.equal(overlapNotice('RIGHT', partial, {...peer,edgeProfile:'LEFT:35:96:12:70'}), 'overlap_mismatch');
  assert.equal(overlapNotice('RIGHT', null, peer), 'overlap_mismatch');
  assert.equal(overlapNotice('RIGHT', partial, {...peer,edgeProfile:undefined}), 'overlap_peer_segment_unavailable');
  assert.equal(overlapNotice('RIGHT', partial, {platform:'ubuntu'}), 'overlap_peer_unsupported');
  assert.equal(overlapNotice('RIGHT', partial, {}), 'overlap_waiting_peer');
  assert.equal(overlapNotice('RIGHT', null, {platform:'ubuntu'}), '');
  assert.equal(overlapNotice('RIGHT', null, {...peer,overlapAvailable:false}), '');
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

test('boundary preview uses the visible axis and leaves unknown peer coordinates normalized', () => {
  assert.deepEqual(boundaryPoint(partial.remote, 50), { percent:65 });
  assert.deepEqual(boundaryPoint(partial.local, 0, 1920), { percent:12, position:230 });
  assert.deepEqual(boundaryPoint(partial.local, 100, 1920), { percent:70, position:1343 });
  assert.equal(boundaryPoint({start:2,end:7}, 0, 3), null);
  assert.equal(boundaryPoint(partial.remote, -1, 720), null);
});
