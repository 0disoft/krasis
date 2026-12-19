import test from 'node:test';
import assert from 'node:assert/strict';
import { nativeCatalogs } from './native-i18n.js';
import { migrationSummary } from './migration-summary.js';

test('migration check shows only complete aggregate counts in each locale', () => {
  for (const messages of Object.values(nativeCatalogs)) {
    const t = key => messages[key];
    const r = {code:'review_required',devices:12,conflicts:34,missing:56,review:78,outdated:true,plan:'private'};
    const text = migrationSummary(r,t);
    assert.match(text,/12.*34.*56.*78/);
    assert.ok(text.endsWith(t('migration_outdated')));
    assert.doesNotMatch(text,/private|[{}]/);
    for (const invalid of [null,{}, {...r,review:-1},{...r,devices:'private'}]) {
      assert.equal(migrationSummary(invalid,t),t('diag_unavailable'));
    }
  }
});

test('route comparison reports only valid aggregate counts and supports older agents',()=>{
  for (const messages of Object.values(nativeCatalogs)) {
    const t = key => messages[key];
    const result = {code:'checked',devices:2,conflicts:0,missing:0,review:0,outdated:false};
    const comparison = {routes:43,mismatches:12,invalid:7,id:'private'};
    const text = migrationSummary({...result,comparison},t);
    assert.match(text,/43.*12.*7/);
    assert.doesNotMatch(text,/private|[{}]/);
    assert.equal(migrationSummary({...result,comparison:{...comparison,mismatches:44}},t),t('diag_unavailable'));
    assert.equal(migrationSummary({...result,comparison:null},t),t('diag_unavailable'));
  }
});
