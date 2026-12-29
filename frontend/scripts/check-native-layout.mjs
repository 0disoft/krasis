// Optional QA with Playwright and the two isolated native-design-preview servers.
import assert from 'node:assert/strict';
import { chromium } from 'playwright-core';

const browser = await chromium.launch({ executablePath: process.env.CHROME_PATH });
const sizes = [[720, 480], [1000, 640], [1280, 800]];
const scenarios = ['CONNECTED', 'permission', 'fault', 'CONNECTED&vertical=1', 'CONNECTED&files=1&update=1'];
const errors = [];
let checked = 0;

function checkBounds(state) {
  const problems = [];
  if (document.documentElement.scrollHeight > innerHeight || document.documentElement.scrollWidth > innerWidth) {
    problems.push('page overflow');
  }
  const selectors = ['.workspace-toolbar', '.workspace-canvas', '.workspace-actions', '.clipboard-strip',
    '.screens', '.screen', '.connection-controls button', '.workspace-actions>button', '.more>button'];
  if (state === 'permission') selectors.push('.input-permission');
  if (state.includes('vertical')) selectors.push('.screens.vertical');
  for (const selector of selectors) {
    const elements = document.querySelectorAll(selector);
    if (!elements.length) problems.push('missing ' + selector);
    for (const el of elements) {
      const r = el.getBoundingClientRect();
      if (r.top < 47 || r.bottom > innerHeight + 1 || r.right > innerWidth + 1 || r.left < -1 ||
          r.width < 16 || r.height < 12 || el.scrollWidth > el.clientWidth + 2 || el.scrollHeight > el.clientHeight + 2) {
        problems.push([selector, r.x, r.y, r.width, r.height, el.scrollWidth, el.scrollHeight]);
      }
    }
  }
  return problems;
}

async function checkActions(page, state) {
  if (state === 'fault') {
    await page.locator('.fault-banner button').first().click();
    await page.waitForSelector('dialog[open][aria-labelledby=diagnostics-title]');
    await page.keyboard.press('Escape');
  }
  if (state !== 'CONNECTED') return;
  await page.setViewportSize({ width: 720, height: 480 });
  const more = page.locator('.more>button');
  await more.click();
  await more.press('ArrowDown');
  assert.equal(await page.evaluate(() => document.activeElement === document.querySelector('#more-actions button')), true);
  await page.keyboard.press('End');
  assert.equal(await page.evaluate(() => document.activeElement === document.querySelector('#more-actions button:last-child')), true);
  await page.keyboard.press('Escape');
  assert.equal(await more.getAttribute('aria-expanded'), 'false');
  for (const [index, title] of ['diagnostics-title', 'workspace-settings-title', 'about-title'].entries()) {
    await more.click();
    await page.locator('#more-actions button').nth(index).click();
    await page.waitForSelector('dialog[open][aria-labelledby=' + title + ']');
    await page.keyboard.press('Escape');
    await page.waitForSelector('dialog[open]', { state: 'hidden' });
    await page.waitForFunction(() => document.activeElement === document.querySelector('.more>button'));
  }
}

async function checkPlatform(port, locale, deviceScaleFactor) {
  const page = await browser.newPage({ locale, deviceScaleFactor });
  page.setDefaultTimeout(5000);
  page.on('pageerror', error => errors.push(error.message));
  for (const state of scenarios) {
    await page.goto('http://127.0.0.1:' + port + '/?long=1&clipboard=on&state=' + state);
    await page.waitForSelector('.both-ready');
    await page.waitForFunction(() => document.querySelectorAll('.screen').length === 2);
    if (state.includes('files')) await page.waitForFunction(() => document.querySelectorAll('.badge').length === 2);
    for (const [width, height] of sizes) {
      await page.setViewportSize({ width, height });
      await page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(() => done(true)))));
      const problems = await page.evaluate(checkBounds, state);
      checked++;
      if (problems.length) errors.push({ port, state, width, height, locale, deviceScaleFactor, problems });
    }
    await checkActions(page, state);
  }
  await page.close();
}

async function checkDesktopChanges(port) {
  const page = await browser.newPage({locale:'en-US',viewport:{width:720,height:480}});
  page.setDefaultTimeout(6000);
  page.on('pageerror', error => errors.push(error.message));
  const open = params => page.goto('http://127.0.0.1:' + port + '/?' + params);
  await open('state=LOCAL');
  await page.locator('.workspace-actions>button').nth(2).click();
  const shelfDialog = page.locator('.shelf-dialog[open]');
  await shelfDialog.getByRole('combobox',{name:'Choose device'}).selectOption('a'.repeat(64));
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    window.switchCalls = 0;
    Call.ByName = async (name,...args) => {
      if (name.endsWith('.SwitchInput')) {
        window.switchCalls++;
        throw new Error('response lost');
      }
      return original(name,...args);
    };
  });
  await shelfDialog.getByRole('button',{name:'Connect input',exact:true}).click();
  await shelfDialog.waitFor({state:'hidden'});
  await page.waitForFunction(() => window.switchCalls === 1);
  await page.getByText('The outcome is unknown. Refresh before trying again.',{exact:true}).waitFor();
  assert.equal(await page.evaluate(() => window.switchCalls), 1);

  await open('state=CONNECTED&inbox=1');
  await page.locator('.workspace-actions>button').nth(2).click();
  const lastFolder = shelfDialog.getByRole('button',{name:'Last received folder'});
  await lastFolder.waitFor();
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    const codes = ['folder_unavailable', 'folder_open_failed', 'unavailable', 'reject'];
    Call.ByName = async (name,...args) => {
      if (!name.endsWith('.DeviceFileOpenFolder') || !codes.length) return original(name,...args);
      const code = codes.shift();
      if (code === 'reject') throw new Error('file service disconnected');
      return {code};
    };
  });
  for (const message of ['The saved folder is unavailable.',
    'Could not open the saved folder in the file manager.', 'The file transfer service is unavailable.',
    'The file transfer service is unavailable.']) {
    await lastFolder.click();
    await shelfDialog.getByText(message,{exact:true}).waitFor();
  }
  await lastFolder.click();
  await shelfDialog.locator('.shelf-notice').waitFor({state:'detached'});

  await open('state=CONNECTED&folder=1');
  await page.locator('.workspace-actions>button').nth(1).click();
  const chooseFolder = page.getByRole('button',{name:'Choose save location'});
  await chooseFolder.click();
  await page.getByRole('button',{name:'Accept all'}).click();
  const copyFolder = page.getByRole('button',{name:'Save a separate copy'});
  await copyFolder.waitFor();
  await page.evaluate(async()=>{
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    Call.ByName = (name,...args) => name.endsWith('.DeviceFileBatchFolder')
      ? Promise.resolve({code:'cancelled'}) : original(name,...args);
  });
  await chooseFolder.click();
  await page.waitForFunction(() => !document.querySelector('.file-batch button:disabled'));
  assert.match(await page.locator('.file-batch .file-directory').textContent(), /Downloads\/Krasis Received/);
  assert.ok(await copyFolder.isVisible(), 'Cancelling reselection must preserve the separate-copy action');
  await copyFolder.click();
  await page.getByText('Accepted · Files are received one at a time.').waitFor();

  await open('state=CONNECTED');
  if (port === 4181) await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    Call.ByName = async (name,...args) => name.endsWith('.KeyboardRefresh')
      ? {schema:'krasis.keyboard-state/v1',peer:args[0],code:'ok',
        local:{caps:'ON',num:'ON',hangul:'OFF'},remote:{caps:'OFF',num:'ON',hangul:'ON'}}
      : original(name,...args);
  });
  await page.locator('.more>button').click();
  await page.locator('#more-actions button').nth(1).click();
  const settings = page.locator('dialog[open][aria-labelledby=workspace-settings-title]');
  await settings.waitFor();
  assert.equal(await settings.locator('.settings-body').evaluate(el => el.scrollTop), 0);
  assert.equal(await page.evaluate(() => document.activeElement.id), 'workspace-settings-title');
  assert.equal(await settings.locator('.package-update, .app-settings button').count(), 0);
  assert.equal(await settings.getByRole('button', {name:'Check for updates', exact:true}).count(), 0);
  if (port === 4181) {
    await settings.getByRole('checkbox', {name:'Automatic updates'}).waitFor();
    const keys = settings.getByRole('table',{name:'Keyboard state'});
    await keys.locator('td.different').first().waitFor();
    assert.deepEqual(await keys.locator('td.different').allTextContents(),['On','Off']);
    assert.equal(await keys.locator('tr td:first-of-type.different').count(),2);
    assert.equal(await keys.locator('tbody td').count(),6);
  }
  await page.keyboard.press('Escape');
  await settings.waitFor({state:'hidden'});
  await page.locator('.workspace-actions>button').nth(3).click();
  const updates = page.locator('dialog[aria-labelledby=update-settings-title]');
  const check = updates.getByRole('button',{name:'Check for updates',exact:true});
  await check.waitFor();
  assert.ok(await check.evaluate(button => {
    const bounds = button.getBoundingClientRect();
    const body = button.closest('.dlg-body').getBoundingClientRect();
    return bounds.top >= body.top && bounds.bottom <= body.bottom;
  }), 'Update check should be visible before scrolling');
  await updates.locator('tbody tr:first-child td [role=status]').first().waitFor();
  await check.click();
  await updates.getByText(port === 4181 ? /Applies automatically when input/ : /Update available.*g635/).first().waitFor();
  if (port === 4181) {
    await open('state=CONNECTED&clipboard=on&update=1');
    await page.locator('.notice-action').click();
    await updates.locator('td.newer').getByText('g635').waitFor();
    await updates.locator('.update-progress').waitFor();
    assert.equal(await updates.locator('.local-actions .upd-send-row [role=status]').count(), 0);
    await page.keyboard.press('Escape');
    await page.waitForFunction(() => document.activeElement === document.querySelector('.notice-action'));
    await open('state=CONNECTED&clipboard=on&update=1&releaseReady=1');
    await page.waitForSelector('.both-ready');
    await page.locator('.workspace-actions>button').nth(3).click();
    await updates.getByText('The Ubuntu peer updates through APT.').waitFor();
    await updates.getByRole('button',{name:'Disconnect briefly and update now'}).click();
    await updates.getByText('Installing update',{exact:true}).waitFor();
  }
  await open('state=CONNECTED&folder=1');
  await page.waitForSelector('.workspace-actions>button:nth-child(2) .badge');
  await page.locator('.workspace-actions>button').nth(1).click();
  await page.waitForSelector('.device-file-body > section:first-child #device-file-incoming-title');
  assert.equal(await page.evaluate(() => document.activeElement.id), 'device-file-incoming-title');
  await page.keyboard.press('Escape');
  await open('state=LOCAL');
  await page.locator('.workspace-actions>button').first().click();
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    window.pointerReads = {speed:0, gesture:0};
    Call.ByName = async (name,...args) => {
      if (name.endsWith('.PointerPercent') && ++window.pointerReads.speed === 1) throw new Error('bridge disconnected');
      if (name.endsWith('.EdgeGesture') && ++window.pointerReads.gesture === 1) return 'unsupported';
      return original(name,...args);
    };
  });
  {
    const panel = page.locator('.device-row + details').first();
    await panel.locator('summary').click();
    const speed = 'Pointer speed · next connection';
    const gesture = 'Edge gesture · next connection';
    for (const label of [speed, gesture]) {
      await panel.getByRole('alert').filter({hasText:label}).waitFor();
      assert.equal(await panel.getByLabel(label).count(),0);
      await panel.getByRole('button',{name:'Refresh · ' + label}).click();
      await panel.getByLabel(label).waitFor();
      if (label === speed) assert.deepEqual(await page.evaluate(() => window.pointerReads),{speed:2,gesture:1});
    }
    assert.equal(await panel.getByRole('alert').count(),0);
    assert.equal(await panel.getByLabel(speed).inputValue(),'100');
    assert.equal(await panel.getByLabel(gesture).inputValue(),'');
    assert.deepEqual(await page.evaluate(() => window.pointerReads),{speed:2,gesture:2});
  }
  await open('state=LOCAL&customSpaces=1');
  await page.locator('.workspace-actions>button').first().click();
  const directory = page.locator('dialog[aria-labelledby=device-directory-title]');
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    let attempts = 0;
    Call.ByName = async (name,...args) => {
      if (name.endsWith('.RecoveryName')) {
        if (++attempts === 1) return {code:'unavailable'};
        if (attempts === 2) throw new Error('bridge disconnected');
      }
      return original(name,...args);
    };
  });
  await directory.locator('.device-row + details > summary').first().click();
  const recovery = directory.getByPlaceholder('laptop.local').first();
  const details = directory.locator('.device-row + details').first();
  const loadError = details.getByRole('alert').filter({hasText:'Preferences unavailable'});
  for (let attempt = 0; attempt < 2; attempt++) {
    await loadError.waitFor();
    assert.equal(await recovery.count(),0);
    await details.getByRole('button',{name:'Refresh',exact:true}).click();
  }
  await recovery.waitFor();
  assert.equal(await loadError.count(),0);
  const longestHost = 'a'.repeat(63) + '.local';
  await recovery.focus();
  await page.keyboard.insertText(longestHost + ':45872');
  await recovery.press('Enter');
  await directory.getByText('Could not save. Check the name.local format.', {exact:true}).first().waitFor();
  assert.equal(await recovery.inputValue(), longestHost + ':45872');
  await recovery.fill(longestHost);
  await recovery.press('Enter');
  await directory.getByText('Saved.', {exact:true}).first().waitFor();
  assert.equal(await recovery.inputValue(), longestHost);
  await directory.getByRole('button',{name:'Fetch shared name'}).first().click();
  await page.waitForFunction(() => document.querySelector('input[placeholder="laptop.local"]')?.value==='desk.local');
  await directory.getByRole('button',{name:'Check file compatibility'}).first().click();
  await directory.getByText('Both devices support file transfer.').first().waitFor();
  {
    const gesture = directory.getByLabel('Edge gesture · next connection').first();
    await gesture.selectOption('double');
    await page.waitForFunction(() => [...document.querySelectorAll('select')].some(s => s.value === 'double'));
  }
  await directory.getByLabel('Pointer speed · next connection').first().selectOption('125');
  await page.waitForFunction(() => [...document.querySelectorAll('select')].some(s => s.value === '125'));
  await recovery.press('Enter');
  await directory.getByText('Saved.', {exact:true}).first().waitFor();
  await directory.getByRole('button',{name:'Organize devices'}).click();
  await directory.getByRole('button',{name:'Change group'}).first().click();
  const groupField = directory.locator('input[list="device-group-names"]');
  for (const label of [' ' + '😀'.repeat(48), '😀'.repeat(48) + 'x', ' '.repeat(96) + 'Desk']) {
    await groupField.fill('');
    await groupField.focus();
    await page.keyboard.insertText(label);
    assert.equal(await groupField.inputValue(), label, 'Group validation must receive the entire pasted value');
  }
  await directory.locator('form:has(input[list="device-group-names"])').getByRole('button',{name:'Cancel'}).click();
  const keySection = directory.getByRole('region', {name:'Input shortcuts', exact:true});
  await keySection.getByRole('checkbox').waitFor({state:'visible'});
  await keySection.getByRole('button',{name:'Edit',exact:true}).click();
  await keySection.locator('select').nth(1).selectOption('a'.repeat(64));
  await keySection.getByRole('button',{name:'Save group'}).click();
  const only = keySection.getByRole('checkbox');
  await only.check();
  await only.uncheck();
  const backup = directory.getByText('Workspace backup and restore',{exact:true});
  await backup.click();
  await directory.getByRole('button',{name:'Back up current settings'}).click();
  const selector = directory.locator('section[aria-labelledby=workspace-profile-title] select').first();
  await selector.selectOption('HOME');
  await page.waitForFunction(() => document.querySelector('section[aria-labelledby=workspace-profile-title] select')?.value==='HOME');
  await backup.click();
  await directory.getByRole('button',{name:'Review backup'}).click();
  await directory.getByRole('button',{name:'Restore this backup'}).click();
  await page.waitForFunction(() => document.querySelector('section[aria-labelledby=workspace-profile-title] select')?.value==='ALL');
  const panel = directory.locator('section[aria-labelledby=workspace-profile-title]');
  await panel.getByRole('button',{name:/Add workspace/}).click();
  const profileForm = panel.locator('form');
  await profileForm.locator('input[type=checkbox]').first().check();
  const profileSave = profileForm.locator('button.primary');
  for (const field of [profileForm.locator('input').first(), profileForm.locator('input[aria-label]').first()]) {
    const label = '😀'.repeat(48);
    await field.focus();
    await page.keyboard.insertText(label);
    assert.equal(await field.inputValue(), label);
    assert.equal(await profileSave.isEnabled(), true);
    await page.keyboard.insertText('가');
    assert.equal(await field.inputValue(), label + '가');
    assert.equal(await profileSave.isDisabled(), true);
    await field.fill(label);
  }
  await profileForm.getByRole('button',{name:'Cancel'}).click();
  const remove = panel.getByRole('button',{name:'Delete',exact:true});
  const selectSpace = async id => {
    await selector.selectOption(id);
    await page.waitForFunction(value => document.querySelector('section[aria-labelledby=workspace-profile-title] select')?.value === value,id);
  };
  await selectSpace('d'.repeat(32));
  await backup.click();
  await panel.getByRole('button',{name:'Back up current settings'}).click();
  await selectSpace('c'.repeat(32));
  await remove.click();
  assert.equal(await remove.count(),2);
  await backup.click();
  await panel.getByRole('button',{name:'Review backup'}).click();
  await panel.getByRole('button',{name:'Restore this backup'}).click();
  await page.waitForFunction(() => document.querySelector('section[aria-labelledby=workspace-profile-title] select')?.value==='d'.repeat(32));
  assert.equal(await remove.count(),1,'Restoring another profile must cancel the previous delete confirmation');
  await remove.click();
  await remove.last().click();
  await page.waitForFunction(() => document.querySelector('section[aria-labelledby=workspace-profile-title] select')?.value==='ALL');
  assert.equal(await selector.locator('option[value="'+'d'.repeat(32)+'"]').count(),0);
  assert.equal(await selector.locator('option[value="'+'c'.repeat(32)+'"]').count(),1);
  await page.keyboard.press('Escape');
  await page.locator('.more>button').click();
  await page.locator('#more-actions button').first().click();
  const overview = page.locator('dialog[aria-labelledby=diagnostics-title] section:has(#diagnostic-peer bdi)');
  await overview.locator('#diagnostic-peer').waitFor();
  await overview.getByText(/p95 · 8.90 ms/).waitFor();
  assert.equal(await overview.locator('.duration').count(),0);
  await overview.locator('button.inspect').click();
  assert.equal(await overview.locator('button.pad').count(),0);
  await open('state=CONNECTED');
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    const finished = Date.now() - 30000;
    Call.ByName = (name,...args) => name.endsWith('.WorkspaceReadiness')
      ? {saved:'none',link:'CONNECTED',online:true,lastSeenMillis:Date.now(),
        localInput:'SEND_RECEIVE',peerInput:'SEND_RECEIVE',
        progress:{events:[{started:finished-2620,finished,attempts:2,reason:'reconnect_heartbeat_timeout'}]}}
      : original(name,...args);
  });
  await page.locator('.more>button').click();
  await page.locator('#more-actions button').first().click();
  await overview.getByText('2.62 s',{exact:true}).waitFor();
  await overview.getByText('Reconnected in 2.62s.',{exact:true}).waitFor();
  assert.equal(await overview.locator('thead th').count(),2);
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    const first = new Promise(resolve => { window.finishStages = () => resolve({applied:100}); });
    window.stageSample = first;
    Call.ByName = (name,...args) => name.endsWith('.HandoffStages') ? window.stageSample : original(name,...args);
  });
  await overview.locator('button.inspect').click();
  await overview.locator('button.pad').click();
  await page.keyboard.down('ArrowRight');
  await page.keyboard.down('ArrowRight');
  await page.keyboard.up('ArrowRight');
  await overview.locator('button.pad').hover();
  await page.mouse.wheel(0,80);
  const completed = overview.locator('button.pad .done');
  await completed.nth(4).waitFor();
  const count = overview.getByText(/Remote inputs applied during this check/);
  await page.evaluate(() => { window.stageSample = {applied:100}; window.finishStages(); });
  await count.filter({hasText:/ 0$/}).waitFor();
  assert.equal(await completed.count(),5);
  await page.evaluate(() => { window.stageSample = null; });
  await count.filter({hasText:/Unknown$/}).waitFor();
  assert.equal(await completed.count(),5);
  await page.evaluate(() => { window.stageSample = {applied:103}; });
  await count.filter({hasText:/ 3$/}).waitFor();
  assert.equal(await completed.count(),5);
  await overview.getByRole('button',{name:'Restart check'}).click();
  await count.filter({hasText:/ 0$/}).waitFor();
  assert.equal(await completed.count(),0);
  await overview.locator('button.inspect').click();
  assert.equal(await overview.locator('button.pad').count(),0);
  await open('bindFailure=1');
  await page.getByRole('button',{name:'Restore listening on this network'}).click();
  await page.getByText('The next retry will use the new address.').waitFor();
  if (port === 4181) {
    await open('state=LOCAL&three=1&four=1');
    await page.locator('.workspace-actions>button').first().click();
    await page.getByText('Switch at screen edges',{exact:false}).click();
    const pickers = page.locator('.pair select');
    for (const [i,key] of ['a','b','c'].entries()) await pickers.nth(i).selectOption(key.repeat(64));
    const source = page.locator('.board [data-edge=LEFT] .screen');
    const dest = page.locator('.board [data-edge=BOTTOM]');
    await source.dragTo(dest);
    await page.getByRole('button',{name:'Apply placement'}).waitFor();
    assert.equal(await source.count(),1);
    await page.getByRole('button',{name:'Apply placement'}).click();
    await dest.locator('.screen').waitFor();
    await page.getByRole('button',{name:'Enable edge switching'}).click();
    await page.getByRole('button',{name:'Disable edge switching'}).click();
    await page.getByRole('button',{name:'Enable edge switching'}).waitFor();

    await open('state=LOCAL&three=1&four=1');
    await page.locator('.workspace-actions>button').first().click();
    await page.getByText('Switch at screen edges',{exact:false}).click();
    const thirdScreen = page.locator('.board [data-edge=RIGHT] .screen');
    await pickers.nth(2).selectOption('c'.repeat(64));
    await thirdScreen.getByText('Study', {exact:true}).waitFor();
    await page.locator('.routes').getByText('Study', {exact:true}).waitFor();
    assert.ok(await page.getByRole('button',{name:'Enable edge switching'}).isDisabled());
    await pickers.first().selectOption('a'.repeat(64));
    await page.locator('.board [data-edge=LEFT] .screen').waitFor();
    await pickers.first().selectOption('');
    await thirdScreen.click();
    assert.equal(await thirdScreen.getAttribute('aria-pressed'), 'true');
    await pickers.nth(2).selectOption('');
    assert.equal(await page.locator('.board').count(), 0);
  }
  await open('state=LOCAL&three=1&dual=1');
  await page.waitForSelector('.screens .screen');
  await page.locator('.workspace-actions>button').first().click();
  await page.getByText('Device switch map',{exact:true}).click();
  await page.waitForSelector('.map button');
  assert.equal(await page.locator('.map button').count(),2);
  const mapToggle = directory.getByRole('button',{name:'Device switch map',exact:true});
  assert.equal(await mapToggle.getAttribute('aria-pressed'),'true');
  await mapToggle.click();
  await directory.locator('.map').waitFor({state:'detached'});
  assert.equal(await directory.locator('.device-row').count(),2);
  await page.keyboard.press('Escape');
  await page.locator('.more>button').click();
  await page.locator('#more-actions button').nth(1).click();
  await page.waitForSelector('.monitor-slot .screens button');
  assert.equal(await page.locator('.monitor-slot .screens button[aria-pressed=true]').count(),1);
  await page.keyboard.press('Escape');
  await page.locator('.monitor-slot').waitFor({state:'detached'});
  await page.locator('.more>button').click();
  await page.locator('#more-actions button').nth(1).click();
  await page.waitForSelector('.monitor-slot .screens button');
  const lostPanels = await page.evaluate(async () => {
    const lost = [];
    for (const [title, content, trigger] of [
      ['workspace-settings-title', '.monitor-slot', '#more-actions button:nth-child(2)'],
      ['update-settings-title', '#update-settings-title', '.workspace-actions>button:nth-child(4)'],
      ['clipboard-shelf-title', '.shelf-body', '.workspace-actions>button[aria-keyshortcuts]'],
    ]) {
      const dialog = document.querySelector('dialog[aria-labelledby="'+title+'"]');
      const open = () => {
        if (trigger.startsWith('#more-actions')) document.querySelector('.more>button').click();
        document.querySelector(trigger).click();
      };
      const close = () => {
        const closed = new Promise(resolve => dialog.addEventListener('close', resolve, {once:true}));
        dialog.querySelector('.dlg-foot button').click();
        return closed;
      };
      if (!dialog.open) open();
      await new Promise(requestAnimationFrame);
      if (!dialog.querySelector(content)) throw new Error('Missing initial panel '+title);
      const closing = close();
      open();
      await closing;
      await new Promise(requestAnimationFrame);
      if (!dialog.open || !dialog.querySelector(content)) lost.push(title);
      await close();
    }
    return lost;
  });
  assert.deepEqual(lostPanels, [], 'A late close event removed a reopened panel');
  await page.locator('.clipboard-strip [role=switch]').click();
  await page.locator('#clipboard-consent-title bdi').getByText('B',{exact:true}).waitFor();
  const ceiling = page.getByLabel('Sync limit for this device');
  await ceiling.selectOption('text');
  await page.waitForFunction(() => document.querySelector('dialog[aria-labelledby=clipboard-consent-title] select')?.value==='text');
  assert.equal(await page.getByRole('button',{name:'Always text and images only'}).isDisabled(),true);
  await ceiling.selectOption('all');
  await page.waitForFunction(() => document.querySelector('dialog[aria-labelledby=clipboard-consent-title] select')?.value==='all');
  await page.getByText('Text only until agent restart',{exact:true}).click();
  await page.locator('#clipboard-state').filter({hasText:'Text only'}).waitFor();
  for (const label of ['Always text only','Always text and images only']) {
    const toggle = page.locator('.clipboard-strip [role=switch]');
    await toggle.click();
    await page.waitForSelector('.clipboard-strip [aria-checked=false]');
    await toggle.click();
    await page.getByRole('button',{name:label,exact:true}).click();
    await page.locator('#clipboard-state').filter({hasText:label}).waitFor();
  }
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    Call.ByName = async (name,...args) => {
      const result = await original(name,...args);
      if (name.endsWith('.ClipboardShelfList')) {
        for (const item of result.items) item.folder = item.kind === 'png' ? 'Images' : 'Notes';
        if (!args[0]) {
          await new Promise(resolve => window.releaseShelfList = resolve);
        } else Call.ByName = original;
      }
      return result;
    };
  });
  await page.keyboard.press('Control+Shift+y');
  await page.waitForFunction(() => !!window.releaseShelfList);
  await page.locator('[data-shelf-search]').fill('QA');
  await page.locator('.shelf-item-summary').first().waitFor();
  await page.evaluate(() => window.releaseShelfList());
  await page.waitForFunction(() => document.querySelectorAll('.shelf-search-row select').length === 2);
  assert.deepEqual(await page.locator('.shelf-search-row select').last().locator('option').evaluateAll(opts => opts.map(o => o.value)), ['', 'Images', 'Notes']);
  assert.deepEqual(await page.locator('.shelf-item-summary bdi').allTextContents(), ['QA sample']);
  await page.locator('.shelf-dialog > .dlg-foot button').click();
  await page.locator('.shelf-dialog .shelf-body').waitFor({state:'detached'});
  await page.keyboard.press('Control+Shift+y');
  await page.waitForSelector('.shelf-dialog[open]');
  const binding = page.getByRole('checkbox',{name:/Open shelf system-wide/});
  const box = await binding.boundingBox();
  assert.ok(box && box.width <= 24, 'Shortcut checkbox must fit its label');
  for (const enabled of [true, false]) {
    await binding.setChecked(enabled);
    await page.keyboard.press('Escape');
    await page.locator('.shelf-dialog .shelf-body').waitFor({state:'detached'});
    await page.keyboard.press('Control+Shift+y');
    await binding.waitFor();
    assert.equal(await binding.isChecked(), enabled, 'shelf shortcut changed after reopening');
    await page.evaluate(async () => {
      const {Call} = await import('/wails/runtime.js');
      const original = Call.ByName;
      Call.ByName = async (name,...args) => {
        if (!name.endsWith('.SetShelfShortcut')) return original(name,...args);
        Call.ByName = original;
        return 'unavailable';
      };
    });
    await binding.click();
    await page.getByText(/Shortcut registration unconfirmed/).waitFor();
    assert.equal(await binding.isChecked(), enabled, 'Failed shortcut change must restore the checkbox');
    await page.keyboard.press('Escape');
    await page.locator('.shelf-dialog .shelf-body').waitFor({state:'detached'});
    await page.keyboard.press('Control+Shift+y');
    await binding.waitFor();
    assert.equal(await binding.isChecked(), enabled, 'Failed shortcut change must preserve saved state');
  }
  const results = page.locator('.shelf-item-summary');
  await results.nth(1).waitFor();
  await page.locator('[data-shelf-search]').press('ArrowDown');
  await results.first().press('ArrowDown');
  assert.equal(await results.nth(1).getAttribute('aria-current'), 'true');
  assert.equal(await page.locator('#shelf-detail h3').innerText(), await results.nth(1).locator('bdi').innerText());
  assert.equal(await page.locator('.item-actions .primary').count(), 1);
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    window.copiedIDs = [];
    Call.ByName = (name,...args) => {
      if (name.endsWith('ClipboardShelfCopy')) window.copiedIDs.push(args[0]);
      return original(name,...args);
    };
  });
  await results.nth(1).press('Enter');
  await page.locator('[data-shelf-search]').press('Enter');
  assert.deepEqual(await page.evaluate(() => window.copiedIDs), [
    await results.nth(1).getAttribute('data-shelf-copy'),
    await results.first().getAttribute('data-shelf-copy')
  ], 'Enter copies the focused row from results and the first match from search');
  await results.nth(1).press('ArrowUp');
  await results.first().press('ArrowUp');
  assert.ok(await page.locator('[data-shelf-search]').evaluate(el => document.activeElement === el));
  await results.first().click();
  await results.first().press('ArrowRight');
  assert.ok(await page.locator('.item-actions .primary').evaluate(el => document.activeElement === el));
  const add = page.locator('.shelf-add');
  const toggle = page.locator('[aria-controls="shelf-editor"]');
  await toggle.click();
  assert.ok(await add.locator('input:not([type])').evaluate(el => el === document.activeElement));
  const title = '😀'.repeat(80);
  await add.locator('input:not([type])').focus();
  await page.keyboard.insertText(title);
  assert.equal(await add.locator('input:not([type])').inputValue(), title);
  const body = add.locator('textarea');
  for (const value of ['a'.repeat(65537), '한'.repeat(21846)]) {
    await body.fill('');
    await body.focus();
    await page.keyboard.insertText(value);
    await add.locator('button.primary').click();
    await page.locator('.shelf-notice').filter({hasText:'64 KiB'}).waitFor();
    assert.equal(await body.inputValue(), value, 'Oversized draft must remain intact');
  }
  await toggle.click();
  assert.ok(await add.isHidden());
  await page.getByRole('button',{name:'Organize',exact:true}).first().click();
  const editor = page.locator('.shelf-items form');
  const tags = Array.from({length:8}, (_, i) => i + '😀'.repeat(31)).join(', ');
  for (const [i, value] of [title, '😀'.repeat(48), tags].entries()) {
    const field = editor.locator('input').nth(i);
    await field.fill('');
    await field.focus();
    await page.keyboard.insertText(value);
    assert.equal(await field.inputValue(), value);
  }
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    Call.ByName = (name,...args) => {
      if (!name.endsWith('.ClipboardShelfLabels')) return original(name,...args);
      Call.ByName = original;
      return new Promise(resolve => { window.failLabelSave = () => resolve('unavailable'); });
    };
  });
  await editor.locator('button.primary').click();
  await page.waitForFunction(() => typeof window.failLabelSave === 'function');
  assert.equal(await editor.locator('input:disabled').count(),3);
  assert.equal(await editor.locator('select:disabled').count(),1);
  assert.equal(await editor.locator('button:disabled').count(),2);
  await page.evaluate(() => window.failLabelSave());
  await editor.locator('button.primary:enabled').waitFor();
  assert.equal(await editor.locator(':disabled').count(),0);
  assert.equal(await editor.locator('input').first().inputValue(),title);
  assert.equal(await editor.locator('input').last().inputValue(),tags);
  await editor.locator('button.primary').click();
  await page.locator('.shelf-item-summary').getByText(title, {exact:true}).waitFor();
  const query = page.locator('[data-shelf-search]');
  await query.focus();
  // The first 64 emoji match the renamed item, but the complete query does not.
  const needle = '😀'.repeat(64) + '가';
  await page.keyboard.insertText(needle);
  assert.equal(await query.inputValue(), needle);
  await page.getByText('No matching items.', {exact:true}).waitFor();
  await query.fill('😀'.repeat(128));
  await page.getByText('No matching items.', {exact:true}).waitFor();
  await page.keyboard.insertText('가');
  await page.getByText('Search queries can contain up to 128 characters.').waitFor();
  assert.equal(await page.locator('[data-shelf-copy]').count(), 0);
  await query.fill(title);
  await page.locator('.shelf-item-summary').getByText(title, {exact:true}).waitFor();
  await query.fill('');
  await page.getByRole('button',{name:'Select items',exact:true}).click();
  await page.getByRole('button',{name:'Delete on shelf visit after 24 hours'}).first().click();
  await page.getByRole('button',{name:'Cancel auto-delete'}).click();
  await page.getByRole('button',{name:'Delete on shelf visit after 24 hours'}).first().waitFor();
  // Control response order only in this preview page before closing it.
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    const items = ['a','b','c'].map(key => ({id:key.repeat(32),kind:'png'}));
    Call.ByName = async (name,...args) => {
      if (name.endsWith('.RecentClipboard')) return {enabled:true,images:true,hours:0,items:args[0]?items:[]};
      if (name.endsWith('.RecentThumbnail')) {
        if (args[0] === items[0].id) return new Promise((_,reject) => {
          window.failOlderThumbnail = () => reject(new Error('late thumbnail failure'));
        });
        if (args[0] === items[2].id) return '';
        return 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=';
      }
      return original(name,...args);
    };
  });
  await page.locator('.shelf-dialog summary').filter({hasText:'Recent clipboard'}).click();
  const images = page.locator('.shelf-dialog .entries article button[aria-expanded]');
  await images.nth(0).click();
  await images.nth(1).click();
  const shown = page.locator('.shelf-dialog .entries article').nth(1).locator('img');
  await shown.waitFor();
  await page.evaluate(async () => { window.failOlderThumbnail(); await new Promise(requestAnimationFrame); });
  assert.equal(await shown.count(), 1, 'Late failure must not close the current thumbnail');
  await images.nth(2).click();
  assert.equal(await images.nth(2).getAttribute('aria-expanded'), 'false', 'Empty thumbnail must allow an immediate retry');
  // Fail one scheduled read and hold the next one until the failed state is checked.
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    let reads = 0;
    Call.ByName = async (name,...args) => {
      if (name.endsWith('.RecentClipboard') && args[0]) {
        if (++reads === 1) throw new Error('temporary clipboard read failure');
        await new Promise(resolve => window.resumeRecentRead = resolve);
        Call.ByName = original;
      }
      return original(name,...args);
    };
  });
  const recentError = shelfDialog.locator('details[open] [role=alert]');
  await recentError.waitFor();
  assert.equal(await images.count(), 0);
  await page.waitForFunction(() => !!window.resumeRecentRead);
  await page.evaluate(() => window.resumeRecentRead());
  await images.nth(2).waitFor();
  assert.equal(await recentError.count(), 0);
  assert.ok(await shelfDialog.getByRole('checkbox',{name:'Record text this session'}).isChecked());
  await open('state=LOCAL&boundary=1');
  const start = settings.locator('.ranges input').first();
  await page.locator('.overlap-fields .ranges').waitFor({state:'attached'});
  await page.evaluate(async () => {
    const {Call} = await import('/wails/runtime.js');
    const original = Call.ByName;
    window.screenReads = 0;
    Call.ByName = async (name,...args) => {
      if (name.endsWith('.BoundaryScreen')) {
        window.screenReads++;
        return {width:1920,height:1080,rotation:0,scale:1000,review:window.screenReview ?? 'first'};
      }
      return original(name,...args);
    };
  });
  const wakeAndCount = () => page.evaluate(async () => {
    window.dispatchEvent(new Event('focus'));
    await new Promise(requestAnimationFrame);
    return window.screenReads;
  });
  const openPlacement = async () => {
    await page.locator('.more>button').click();
    await page.locator('#more-actions button').nth(1).click();
    await settings.locator('.overlap-fields .tile small').waitFor();
  };
  assert.equal(await wakeAndCount(),0);
  await openPlacement();
  const initialReads = await page.evaluate(() => window.screenReads);
  assert.ok(initialReads > 0);
  assert.ok(await wakeAndCount() > initialReads);
  await start.fill('25');
  await settings.evaluate(dialog => new Promise(resolve => {
    dialog.addEventListener('close', () => requestAnimationFrame(resolve), {once:true});
    dialog.close();
  }));
  const closedReads = await page.evaluate(() => {
    window.screenReview = 'changed';
    return window.screenReads;
  });
  assert.equal(await wakeAndCount(),closedReads);
  await openPlacement();
  await settings.getByText('Placement changed. Review it again.',{exact:true}).waitFor();
  assert.equal(await start.inputValue(),'25');
  assert.equal(await settings.getByRole('button',{name:'Save segment'}).isDisabled(),true);
  await open('state=LOCAL&three=1&shortcutFailure=1');
  await page.locator('.workspace-actions>button').first().click();
  for (let attempt = 0; attempt < 2; attempt++) {
    await keySection.getByRole('alert').waitFor();
    assert.equal(await keySection.getByRole('button',{name:'Edit',exact:true}).count(),0);
    assert.equal(await keySection.getByRole('checkbox').isDisabled(),true);
    await keySection.getByRole('button',{name:'Refresh',exact:true}).click();
  }
  await keySection.getByRole('button',{name:'Edit',exact:true}).click();
  const fields = keySection.locator('select');
  assert.equal(await fields.nth(0).inputValue(),'7');
  assert.equal(await fields.nth(1).inputValue(),'b'.repeat(64));
  await fields.nth(3).selectOption('a'.repeat(64));
  await keySection.getByRole('button',{name:'Save group'}).click();
  await keySection.getByText(/Ctrl \+ Alt \+ 7 → Desk/).waitFor();
  await keySection.getByText(/Ctrl \+ Alt \+ 1 → B/).waitFor();
  await open('state=LOCAL&three=1&recommendations=1');
  await page.locator('.workspace-actions>button').first().click();
  await directory.getByRole('button',{name:'Organize devices'}).click();
  const suggested = directory.locator('.suggest');
  const changeOnlinePeer = async index => {
    await page.evaluate(async i => {
      const {Call} = await import('/wails/runtime.js');
      const original = Call.ByName;
      Call.ByName = async (name,...args) => {
        const result = await original(name,...args);
        if (/\.Refresh(Now)?$/.test(name)) result.peers.forEach((p,j) => p.online = i === j);
        return result;
      };
      window.dispatchEvent(new Event('focus'));
    },index);
    await directory.locator('.device-heading').nth(index).getByText('Online',{exact:true}).waitFor();
  };
  for (const index of [0,1]) {
    await changeOnlinePeer(index);
    await suggested.filter({hasText:'Workspace '+(index+1)}).waitFor();
    await directory.locator('.suggest + button').click();
    await suggested.waitFor({state:'detached'});
  }
  await changeOnlinePeer(0);
  assert.equal(await suggested.count(),0,'Dismissing another workspace must keep the first one hidden');
  await page.close();
}

try {
  for (const port of [4181,4182]) await checkDesktopChanges(port);
  for (const scale of [1, 1.25, 1.5]) {
    for (const locale of ['ko-KR', 'en-US']) {
      await Promise.all([4181, 4182].map(port => checkPlatform(port, locale, scale)));
    }
  }
  assert.deepEqual(errors, []);
  console.log('Passed', checked, 'native layout scenarios');
} finally {
  await browser.close();
}
