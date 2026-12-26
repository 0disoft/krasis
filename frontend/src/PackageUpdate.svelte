<script>
  import { getContext } from 'svelte';
  import { statusContext } from './status-hub.js';
  const statuses = getContext(statusContext);
  import { onMount } from 'svelte';
  import { nativeText } from './native-i18n.js';

  let { locale, progress = '' } = $props();
  let snapshot = $state({ state: 'IDLE', generation: 0 });
  let call = $state.raw();
  let requesting = $state(false);
  let disposed = false;
  const t = key => nativeText(locale, key);

  async function read(method) {
    try {
      const result = await call(method);
      const states = ['IDLE', 'CHECKING', 'INSTALLING', 'RESTARTING', 'WAITING_SAFE', 'WAITING_SAFE_RESTART', 'AVAILABLE', 'CURRENT', 'FAILED', 'UNAVAILABLE'];
      if (states.includes(result?.state) && Number.isInteger(result.generation) && result.generation >= 0 && result.generation <= 1000000) return result;
    } catch { /* The bridge can be unavailable while the application restarts. */ }
    return { state: 'UNAVAILABLE', generation: 0 };
  }

  const disabled = $derived(!call || requesting || ['CHECKING','INSTALLING','RESTARTING','WAITING_SAFE','UNAVAILABLE'].includes(snapshot.state));

  async function update(method) {
    if (disabled) return;
    requesting = true;
    const next = await read(method);
    if (!disposed) { snapshot = next; requesting = false; statuses.invalidate('package'); }
  }

  onMount(() => {
    let unsubscribe;
    void (async () => {
      try {
        const { Call } = await import(/* @vite-ignore */ '/wails/runtime.js');
        if (disposed) return;
        call = method => Call.ByName('github.com/0disoft/krasis/internal/workspacehost.WorkspaceService.' + method);
        unsubscribe = statuses.subscribe('package', {
          interval: () => 1500,
          read: () => read('PackageUpdateStatus'),
          apply: next => { if (!requesting) snapshot = next; },
        });
      } catch { if (!disposed) snapshot = { state: 'UNAVAILABLE', generation: 0 }; }
    })();
    return () => { disposed = true; unsubscribe?.(); };
  });
</script>
<div class="package-update">
  <button type="button" {disabled} onclick={() => update('CheckPackageUpdate')}>{t('app_check_updates')}</button>
  <button type="button" {disabled} onclick={() => update('StartPackageUpdate')}>{t('upd_install_now')}</button>
  {#if progress || snapshot.state !== 'IDLE'}
    <span role="status">{progress || t('upd_apt_' + snapshot.state)}{#if snapshot.generation > 0 && (!progress || ['INSTALLING','RESTARTING','WAITING_SAFE'].includes(snapshot.state))} · g{snapshot.generation}{/if}</span>
  {/if}
</div>
<style>.package-update{display:flex;align-items:center;flex-wrap:wrap;gap:10px}.package-update button:first-child{background:#49396b}.package-update button:first-child:hover:not(:disabled){background:#594481}.package-update span{font-size:13px}</style>
