import contract from '../../internal/appsettings/status-contract.json' with { type: 'json' };

const schema = contract.schema;
const codes = new Set(Object.values(contract.codes));
export const emptyAppSettings = () => ({schema,code:contract.codes.Unavailable,startAtLogin:false,autoUpdate:false,preferencesKnown:false});
export function appSettingsNoticeCode(settings, busy) {
  return busy ? 'checking' : settings.code;
}
const releaseNotices = {
  ko: {IDLE:'',CHECKING:'업데이트 확인 중',UNCONFIGURED:'공개 배포 준비 중',FAILED:'업데이트 확인 실패',CANCELLED:'자동 업데이트 중지됨',CURRENT:'최신 버전',AVAILABLE:'새 버전 있음',DOWNLOADING:'업데이트 다운로드 중',APPLYING:'업데이트 설치 중',INSTALL_FAILED:'업데이트를 시작하지 못했습니다'},
  en: {IDLE:'',CHECKING:'Checking for updates',UNCONFIGURED:'Public releases not configured',FAILED:'Update check failed',CANCELLED:'Automatic updating stopped',CURRENT:'Up to date',AVAILABLE:'Update available',DOWNLOADING:'Downloading update',APPLYING:'Installing update',INSTALL_FAILED:'Could not start the update'}
};
export function appReleaseNotice(state, settings, locale = 'ko', readyGeneration = 0) {
  const ko = locale === 'ko';
  if (!['READY','APPLYING'].includes(state) && readyGeneration > 0) {
    const retained = ko ? '다운로드한 업데이트 보관 중' : 'Downloaded update retained';
    return `${releaseNotices[ko ? 'ko' : 'en'][state] ?? ''} · ${retained}`;
  }
  if (state !== 'READY') return releaseNotices[ko ? 'ko' : 'en'][state] ?? '';
  if (!settings || !settings.preferencesKnown || settings.code === contract.codes.Unavailable || typeof settings.autoUpdate !== 'boolean') {
    return ko ? '다운로드 완료 · 자동 업데이트 설정 확인 필요' : 'Downloaded · Verify automatic update settings';
  }
  if (!settings.autoUpdate) {
    return ko ? '다운로드 완료 · 자동 업데이트를 켜면 적용' : 'Downloaded · Enable automatic updates to apply';
  }
  return ko ? '입력을 쉬거나 연결이 해제되면 자동 적용' : 'Applies automatically when input is idle or disconnected';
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
