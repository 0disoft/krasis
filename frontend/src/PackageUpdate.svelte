<script>
  import { getContext } from 'svelte';
  import { statusContext } from './status-hub.js';
  const statuses = getContext(statusContext);
  import { onMount } from 'svelte';
  import { nativeText } from './native-i18n.js';

  let { device, locale, progress = '' } = $props();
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

  const message = $derived(snapshot.state === 'CURRENT' && device?.report &&
    ['MISMATCH','UNCONFIRMED','RECONNECTED','APPROVAL'].includes(device.state)
      ? t('overview_' + device.state) : progress || t('upd_apt_' + snapshot.state));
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
<div class="package-update upd-send-row">
  <button type="button" {disabled} onclick={() => update('CheckPackageUpdate')}>{t('app_check_updates')}</button>
  <button type="button" {disabled} onclick={() => update('StartPackageUpdate')}>{t('upd_install_now')}</button>
  {#if progress || snapshot.state !== 'IDLE'}
    <span role="status">{message}{#if snapshot.generation > 0 && (!progress || ['INSTALLING','RESTARTING','WAITING_SAFE'].includes(snapshot.state))} · g{snapshot.generation}{/if}</span>
  {/if}
</div>
