import test from 'node:test';
import assert from 'node:assert/strict';
import { waitLabel } from './input-wait.js';

test('input wait distinguishes absent samples, inclusive caps and overflow', () => {
  for (const invalid of [undefined, null, 0, -2, '250', 100001]) assert.equal(waitLabel(invalid), '—');
  assert.equal(waitLabel(250), '≤ 0.25 ms');
  assert.equal(waitLabel(100000), '≤ 100 ms');
  assert.equal(waitLabel(-1), '> 100 ms');
});
