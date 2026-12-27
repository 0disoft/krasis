<script>
  import { getContext } from 'svelte';
  import { statusContext } from './status-hub.js';
  const statuses = getContext(statusContext);
  import { nativeText } from './native-i18n.js';
  import { onMount, untrack } from 'svelte';
  import { appReleaseNotice, appSettingsNoticeCode, createAppSettingsBridge, emptyAppSettings } from './app-settings-bridge.js';
  let { locale = 'ko', active = false, onStatus } = $props();
  let value = $state(emptyAppSettings());
  let busy = $state(true);
  let bridge = $state.raw();
  let disposed = false;
  let release = $state({state:'IDLE',generation:0});
  let checking = $state(false);
  let releaseEpoch = 0;
  const t = key => nativeText(locale, key);
  $effect(() => { onStatus?.(appSettingsNoticeCode(value, busy), release.state, busy ? null : value, release.readyGeneration ?? 0); });
  $effect(() => { if (active && bridge) void untrack(refreshSettings); });
  async function refreshSettings() {
    if (!bridge || busy || disposed) return;
    busy = true;
    const next = await bridge.status();
    if (!disposed) { value = next; busy = false; }
  }
  async function change(field, key) {
    const requested = field.checked;
    field.checked = value[key];
    if (!bridge || busy || disposed) return;
    busy = true;
    const next = await bridge.set(
      key === 'startAtLogin' ? requested : value.startAtLogin,
      key === 'autoUpdate' ? requested : value.autoUpdate,
    );
    if (!disposed) { value=next; busy=false; }
  }
  async function checkRelease() {
    if (!bridge || checking || disposed || ['CHECKING','DOWNLOADING','APPLYING'].includes(release.state)) return;
    checking = true;
    const epoch = ++releaseEpoch;
    release = {state:'CHECKING',generation:0,readyGeneration:release.readyGeneration ?? 0};
    try {
      const next = await bridge.check();
      if (!disposed && epoch === releaseEpoch) release = next;
    } finally { if (!disposed) checking = false; }
  }
  async function installRelease() {
    if (!bridge || checking || disposed || !value.autoUpdate || release.state !== 'READY') return;
    const epoch = ++releaseEpoch;
    checking = true;
    try {
      const next = await bridge.install();
      if (!disposed && epoch === releaseEpoch) release = next;
    } finally { if (!disposed) checking = false; }
  }
  onMount(() => {
    let unsubscribe;
    void (async () => {
      try {
        const { Call } = await import(/* @vite-ignore */ '/wails/runtime.js');
        const name='github.com/0disoft/krasis/internal/workspacehost.WorkspaceService.';
        bridge=createAppSettingsBridge({AppSettings:()=>Call.ByName(name+'AppSettings'),SetAppSettings:(startup,update)=>Call.ByName(name+'SetAppSettings',startup,update),ReleaseStatus:()=>Call.ByName(name+'ReleaseStatus'),CheckRelease:()=>Call.ByName(name+'CheckRelease'),InstallRelease:()=>Call.ByName(name+'InstallRelease')});
        const next=await bridge.status();
        if(!disposed)value=next;
        if (!disposed) unsubscribe = statuses.subscribe('release', {
          interval: () => document.hidden && !['CHECKING','DOWNLOADING','APPLYING','READY'].includes(release.state) ? 15000 : 3000,
          read: async () => {
            if (checking) return;
            const epoch = releaseEpoch;
            return {epoch, next:await bridge.release()};
          },
          apply: ({epoch, next}) => {
            if (!disposed && epoch === releaseEpoch && !checking) release = next;
          },
        });
      } catch { if(!disposed)value=emptyAppSettings();
      } finally { if(!disposed)busy=false; }
    })();
    return()=>{disposed=true;unsubscribe?.();};
  });
  export function updateControls() { return releaseControls; }
</script>
{#snippet releaseControls(statusShown)}
  <button type="button" disabled={!bridge || checking || ['CHECKING','DOWNLOADING','APPLYING'].includes(release.state)} onclick={checkRelease}>{t('app_check_updates')}</button>
  {#if release.state === 'READY' && value.autoUpdate}<button type="button" class="primary" disabled={checking} onclick={installRelease}>{t('prefs_install')}</button>{/if}
  {#if statusShown && release.state === 'CURRENT'}
    {#if release.readyGeneration > 0}<span role="status">{t('release_retained')}</span>{/if}
  {:else if release.state !== 'IDLE'}<span role="status">{appReleaseNotice(release.state, busy ? null : value, locale, release.readyGeneration)}</span>{/if}
{/snippet}
<div class="app-settings">
  <label><input type="checkbox" checked={value.startAtLogin} indeterminate={!value.preferencesKnown} disabled={busy || !value.preferencesKnown} onchange={e=>change(e.currentTarget,'startAtLogin')} />{t('prefs_start')}</label>
  <label><input type="checkbox" checked={value.autoUpdate} indeterminate={!value.preferencesKnown} disabled={busy || !value.preferencesKnown} onchange={e=>change(e.currentTarget,'autoUpdate')} />{t('prefs_auto')}</label>
  {#if !busy && !value.preferencesKnown}<span role="status">{t('prefs_unavailable')}</span>{/if}
  {#if !busy}
  {#if value.code === 'start_menu_failed'}<span role="status">{t('prefs_start_failed')}</span>
  {:else if value.code === 'recovery_failed'}<span role="status">{t('prefs_recovery_failed')}</span>
  {:else if value.code === 'rollback_failed'}<span role="alert">{t('prefs_rollback_failed')}</span>
  {:else if value.code !== 'ok'}<span role="status">{t('prefs_failed')}</span>{/if}
  {/if}
</div>
<style>.app-settings{display:flex;flex-wrap:wrap;gap:16px}.app-settings label{display:flex;align-items:center;gap:8px;font-size:14px}.app-settings input{accent-color:var(--purple,#8751cd);width:16px;height:16px}.app-settings span{font-size:13px}</style>
