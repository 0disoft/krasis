import test from 'node:test';
import assert from 'node:assert/strict';
import {verifiedRate} from './file-rate.js';
test('verified rate excludes previous peers, stalls, rewinds and suspended jobs', () => {
  const job = {id:'1',peer:'a',state:'RECEIVING',verified:400,bytes:1000};
  const first = verifiedRate(null, job, 0);
  const next = {...job,verified:800};
  assert.equal(verifiedRate(first, next, 2000).rate, 200);
  assert.equal(verifiedRate(first, next, 2000).remaining, 1);
  for (const change of [{peer:'b'},{id:'2'},{verified:250},{verified:400}])
    assert.equal(verifiedRate(first, {...next,...change}, 2000).rate, 0);
  assert.equal(verifiedRate(first, next, 10000).rate, 0);
  assert.equal(verifiedRate(first, {...next,link:'WAITING_LINK'}, 500), null);
});
