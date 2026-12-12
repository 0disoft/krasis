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

try {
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
