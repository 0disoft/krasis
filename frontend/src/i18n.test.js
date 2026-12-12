import test from 'node:test';
import assert from 'node:assert/strict';
import { messages, resolveLocale, translate } from './i18n.js';

test('catalogs have identical keys and placeholders', () => {
  assert.deepEqual(Object.keys(messages.ko).sort(), Object.keys(messages.en).sort());
  for (const key of Object.keys(messages.en)) {
    assert.deepEqual(messages.ko[key].match(/\{\w+\}/g), messages.en[key].match(/\{\w+\}/g));
  }
});
test('explicit choice takes precedence and locale matching is bounded', () => {
  assert.equal(resolveLocale('en', ['ko-KR']), 'en');
  assert.equal(resolveLocale(null, ['ko-KR']), 'ko');
  assert.equal(resolveLocale('constructor', ['fr-FR']), 'fr');
  assert.equal(resolveLocale(null, ['de-DE', 'en-US']), 'en');
});
test('interpolation and missing keys fail visibly', () => {
  assert.equal(translate('ko', 'rearmValue', { value: 32 }), '32px');
  assert.throws(() => translate('ko', 'missing'));
  assert.throws(() => translate('en', 'rearmValue'));
});

import { isLocale, languageNames } from './locales.js';
import { nativeCatalogs, nativeText } from './native-i18n.js';

test('all six native and preview languages have matching, nonempty messages and placeholders', () => {
  const codes = ['en', 'ko', 'zh-Hans', 'hi', 'es', 'fr'];
  assert.deepEqual(Object.keys(languageNames), codes);
  const tokens = text => (text.match(/\{\w+\}/g) ?? []).sort();
  for (const catalogs of [nativeCatalogs, messages]) {
    assert.deepEqual(Object.keys(catalogs).sort(), [...codes].sort());
    for (const code of codes) {
      assert.deepEqual(Object.keys(catalogs[code]).sort(), Object.keys(catalogs.en).sort());
      for (const [key, english] of Object.entries(catalogs.en)) {
        const value = catalogs[code][key];
        assert.ok(value.trim(), code + '/' + key);
        assert.deepEqual(tokens(value), tokens(english), code + '/' + key);
      }
      assert.equal(nativeText(code, 'constructor'), nativeCatalogs[code].unavailable);
    }
  }
});

test('regional preferences respect the saved selection and simplified Chinese script', () => {
  for (const [tag, expected] of Object.entries({'ko_KR.UTF-8':'ko','en-US':'en','zh':'zh-Hans','zh-Hans-CN':'zh-Hans','zh-SG':'zh-Hans','zh_CN':'zh-Hans','hi-IN':'hi','es-MX':'es','fr-CA':'fr'})) {
    assert.equal(resolveLocale(null, ['de', tag]), expected);
    assert.equal(resolveLocale(expected, ['ko-KR']), expected);
  }
  assert.equal(resolveLocale(null, ['zh-Hant-TW', 'fr']), 'fr');
  assert.equal(resolveLocale(null, ['zh-TW']), 'en');
  assert.equal(resolveLocale('constructor', []), 'en');
  assert.equal(isLocale('__proto__'), false);
});
