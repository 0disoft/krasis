import { nativeText, nativeCatalogs } from './native-i18n.js';
import contract from '../../internal/appsettings/status-contract.json' with { type: 'json' };

const schema = contract.schema;
const codes = new Set(Object.values(contract.codes));
export const emptyAppSettings = () => ({schema,code:contract.codes.Unavailable,startAtLogin:false,autoUpdate:false,preferencesKnown:false});
export function appSettingsNoticeCode(settings, busy) {
  return busy ? 'checking' : settings.code;
}
export function appReleaseNotice(state, settings, locale = 'ko', readyGeneration = 0) {
  const t = key => nativeText(locale, key);
  const status = Object.hasOwn(nativeCatalogs.en, 'release_' + state) ? t('release_' + state) : '';
  if (!['READY','APPLYING'].includes(state) && readyGeneration > 0) {
    const retained = t('release_retained');
    return `${status} · ${retained}`;
  }
  if (state !== 'READY') return status;
  if (!settings || !settings.preferencesKnown || settings.code === contract.codes.Unavailable || typeof settings.autoUpdate !== 'boolean') {
    return t('release_verify');
  }
  if (!settings.autoUpdate) {
    return t('release_enable');
  }
  return t('release_idle');
}
export function createAppSettingsBridge(binding) {
  let busy = false;
  async function call(method, ...args) {
    if (busy) return emptyAppSettings();
    busy = true;
    try {
      const value = await binding[method](...args);
      if (!value || value.schema !== schema || !codes.has(value.code) || typeof value.startAtLogin !== 'boolean' || typeof value.autoUpdate !== 'boolean') return emptyAppSettings();
      if (value.preferencesKnown !== undefined && typeof value.preferencesKnown !== 'boolean') return emptyAppSettings();
      // Older hosts only prove loaded preferences with an ok response.
      const preferencesKnown = value.preferencesKnown ?? (value.code === contract.codes.OK);
      if (value.code === contract.codes.OK && !preferencesKnown) return emptyAppSettings();
      return {schema,code:value.code,startAtLogin:preferencesKnown && value.startAtLogin,autoUpdate:preferencesKnown && value.autoUpdate,preferencesKnown};
    } catch { return emptyAppSettings(); }
    finally { busy = false; }
  }
  const releaseStates = new Set(['IDLE','CHECKING','UNCONFIGURED','FAILED','CANCELLED','CURRENT','AVAILABLE','DOWNLOADING','READY','APPLYING','INSTALL_FAILED']);
  async function release(method) {
    try {
      const value=await binding[method]();
      if(!value || !releaseStates.has(value.state) || !Number.isInteger(value.generation) || value.generation<0 || value.generation>1000000) return {state:'FAILED',generation:0};
      const readyGeneration = value.readyGeneration ?? 0;
      if (!Number.isInteger(readyGeneration) || readyGeneration < 0 || readyGeneration > 1000000) return {state:'FAILED',generation:0,readyGeneration:0};
      return {state:value.state,generation:value.generation,readyGeneration};
    } catch { return {state:'FAILED',generation:0}; }
  }
  async function set(startup,update) {
    if(typeof startup!=='boolean'||typeof update!=='boolean') return emptyAppSettings();
    const result=await call('SetAppSettings',startup,update);
    if(result.code===contract.codes.OK) return result;
    const actual=await call('AppSettings');
    return {...actual,code:result.code};
  }
  return {status:()=>call('AppSettings'),set,release:()=>release('ReleaseStatus'),check:()=>release('CheckRelease'),install:()=>release('InstallRelease')};
}
