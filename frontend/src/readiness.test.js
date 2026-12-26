import test from 'node:test';
import assert from 'node:assert/strict';
import { nativeCatalogs } from './native-i18n.js';
import { readinessView } from './readiness.js';

const baseline = {saved:'none', link:'CONNECTED', online:true, lastSeenMillis:10000,
  localInput:'SEND_RECEIVE', peerInput:'SEND_RECEIVE'};
const read = (patch, now=11000) => readinessView({...baseline,...patch},now,now-50);

test('both selected devices have one localized next step, independent of the saved decision', () => {
  const cases = [
    [{}, 'rd_ok','rd_ok'],
    [{saved:'staged'},'rd_ok','rd_ok'],
    [{saved:'prepared'},'rd_keep','rd_keep'],
    [{saved:'release'},'rd_stop','rd_wait'],
    [{saved:'selection'},'rd_keep','rd_keep'],
    [{saved:'applied',vote:true},'rd_keep','rd_keep'],
    [{saved:'committed',link:'LOCAL',localInput:''},'rd_wait','rd_wait'],
    [{localInput:'WAITING_PERMISSION',link:'CONNECTING'},'rd_allow','rd_wait'],
    [{peerInput:'PERMISSION_EXPIRED',link:'LOCAL'},'rd_wait','input_permission_retry'],
    [{localInput:'SEND_ONLY'},'rd_review','rd_ok'],
    [{online:false},'rd_check','rd_check'],
  ];
  for (const catalog of Object.values(nativeCatalogs)) {
    for (const [patch, here, there] of cases) {
      const view = read(patch);
      assert.deepEqual([view.here,view.there],[here,there]);
      for (const key of [view.saved,view.link,view.local,view.remote,here,there,'rd_seen','rd_vote','rd_expired']) assert.ok(catalog[key]?.trim(),key);
    }
  }
});

test('stale, future, and missing observations cannot imply readiness', () => {
  assert.equal(read({},16000).remote,'rd_receive');
  for (const view of [read({},16001),read({online:false}),read({lastSeenMillis:12000}),read({lastSeenMillis:0})]) {
    assert.equal(view.fresh,false);
    assert.equal(view.remote,'ws_unknown');
    assert.notEqual(view.here,'rd_ok');
    assert.notEqual(view.there,'rd_ok');
  }
  assert.equal(readinessView(baseline,16001,10000),null);
  assert.equal(readinessView(baseline,9000,10000),null);
  assert.equal(read({saved:'private'}),null);
  assert.equal(read({link:'private'}),null);
  assert.equal(read({peerInput:'private'}).remote,'ws_unknown');
});

test('unanimous recovery distinguishes the missing peer and local input gates', () => {
  const recovery = {saved:'applied', vote:true, link:'RECONNECTING'};
  assert.equal(read({...recovery, recovery:'network', missing:true}).there, 'rd_check');
  assert.equal(read({...recovery, recovery:'network'}).there, 'rd_wait');
  assert.equal(read({...recovery, recovery:'permission'}).here, 'rd_allow');
  assert.equal(read({...recovery, recovery:'locked'}).here, 'rd_unlock');
  assert.equal(read({...recovery, recovery:'locked', saved:'release'}).here, 'rd_stop');
  for (const catalog of Object.values(nativeCatalogs)) assert.ok(catalog.rd_unlock);
});

test('feature readiness uses the current layout and expires peer evidence independently', () => {
  const sample = {edge:'BOTTOM',clipboardLocal:'WAITING_PERMISSION',clipboardPeer:'READY',fileLink:'RESUMING'};
  const view = read(sample);
  assert.equal(view.edge, 'below');
  assert.equal(view.clipboardLocal, 'clipboard_access_WAITING_PERMISSION');
  assert.equal(view.clipboardPeer, 'clipboard_access_READY');
  assert.equal(view.fileLink, 'device_file_RESUMING');
  const stale = read({...sample, link:'RECONNECTING'},16001);
  assert.equal(stale.edge, undefined);
  assert.equal(stale.clipboardPeer, 'clipboard_access_UNKNOWN');
  assert.equal(stale.clipboardLocal, view.clipboardLocal);
  const invalid = read({edge:'constructor',clipboardLocal:'private',fileLink:'private'});
  assert.equal(invalid.fileLink, undefined);
  assert.equal(invalid.edge, undefined);
  assert.equal(invalid.clipboardLocal, 'clipboard_access_UNKNOWN');
  for (const catalog of Object.values(nativeCatalogs)) {
    for (const key of [view.edge,view.clipboardLocal,view.clipboardPeer,view.fileLink,'placement_settings','clipboard_access_label','left','right','above']) assert.ok(catalog[key]?.trim(),key);
  }
});

test('input group labels use authority generations without rounding or exposing raw phases', () => {
  const group = {id:'a'.repeat(32), floor:'9007199254740993', revision:'1'};
  for (const phase of ['upgrade_prepared','upgrade_done','rollback_prepared','reserved','released',
      'swap_prepared','swap_released','swap_committed','swap_aborted']) {
    const value = read({group:{...group,phase}}).group;
    assert.equal(value.floor,group.floor);
    assert.notEqual(value.label,'ws_unknown');
    for (const catalog of Object.values(nativeCatalogs)) {
      assert.ok(catalog[value.label]?.trim());
      assert.match(catalog.rd_group_term, /\{n\}.*\{r\}/);
    }
  }
  assert.equal(read({group:{...group,phase:'future'}}).group.label,'ws_unknown');
  assert.equal(read({group:{...group,id:'invalid'}}).group,null);
});
