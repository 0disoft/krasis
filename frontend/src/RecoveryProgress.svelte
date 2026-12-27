<script>
  import { recoveryView } from './recovery-progress.js';
  import { readinessView } from './readiness.js';

  let { t, state: linkState, capturePhase, peer, read, retry, busy, diagnose, linkDown } = $props();
  const id = $derived(peer.fingerprint);
  let sample = $state.raw(), now = $state(0), pending = $state(false), failed = $state(false);
  const view = $derived(recoveryView(sample,linkState,now));
  const features = $derived(view?.finished ? readinessView(sample.value,now,sample.at) : null);
  $effect(() => {
    const current = linkState, fp = id, request = read;
    sample = undefined;
    failed = false;
    if (!request || !['RECONNECTING','CONNECTED'].includes(current)) return;
    let active = true, timer;
    const tick = () => { now = Date.now(); };
    tick();
    const clock = setInterval(tick,250);
    async function poll() {
      const at = Date.now();
      let value;
      try { value = await request(fp); } catch { /* Older agents have no progress. */ }
      if (!active) return;
      tick();
      sample = {value,at};
      if (current === 'RECONNECTING' || recoveryView(sample,current,Date.now())) {
        timer = setTimeout(poll,1000);
      } else clearInterval(clock);
    }
    void poll();
    return () => { active=false; clearTimeout(timer); clearInterval(clock); };
  });
  async function wake() {
    if (!view?.canRetry || busy || pending) return;
    pending = true;
    const started = view.started;
    try {
      const ok = await retry(peer.alias,id);
      if (view?.started === started) failed = !ok;
    } catch { if (view?.started === started) failed = true; }
    finally { pending = false; }
  }
</script>
{#if linkState === 'CONNECTED' && capturePhase}
  <section role="status">
    <strong><bdi>{peer.alias}</bdi></strong> · {t(({ INPUT_RECOVERY: 'rc_input_recovery', MOTION_PAUSED: 'rc_motion_paused', CLICK_CANCELED: 'rc_click_canceled' })[capturePhase] ?? 'rc_delayed')}
  </section>
{:else if view}
  <section aria-label={t('rc_history')}>
    <div class="row">
      <strong><bdi>{peer.alias}</bdi></strong>
      {#if view.finished}
        <span role="status">{t(view.initial ? 'rc_connected' : 'rc_restored').replace('{n}',view.seconds)}</span>
        {#if view.updated}<span>{t('rc_saved')}</span>{/if}
      {:else}
        <span>{t('rc_attempts').replace('{n}',view.attempts)}</span>
        {#if view.wait}<span>{t('rc_next').replace('{n}',view.wait)}</span>
        {:else if view.verifying}<span role="status">{t('rc_authenticating')}</span>
        {:else if view.searching}<span role="status">{t('rc_search')}</span>
        {:else}<span>{t('RECONNECTING')}</span>{/if}
        {#if retry}<button disabled={!view.canRetry || pending || busy} onclick={wake}>{t('rc_now')}</button>{/if}
        {#if view.prolonged}<button onclick={diagnose}>{t('diag_title')}</button>{/if}
      {/if}
    </div>
    {#if view.finished && features}
      <div class="row muted">
        <span>{t('ws_input')} · {t(features.local)}</span>
        <span>{t('clipboard')} · {t(features.clipboardLocal)} / {t(features.clipboardPeer)}</span>
        <span>{t('device_files')} · {t(features.fileLink || (features.fresh && peer.deviceFiles ? 'device_files_supported' : 'device_files_not_advertised'))}</span>
      </div>
    {:else if !view.finished && !view.searching && !view.verifying && (view.urgent || view.prolonged)}
      <div role="status">{t(linkDown ? 'rc_offline' : view.advice)}</div>
    {/if}
    {#if failed && view.canRetry}<div role="status">{t('rc_retry_failed')}</div>{/if}
  </section>
{/if}
<style>
  section { padding:7px 12px; border:1px solid var(--line); border-radius:10px; font-size:13px; overflow-wrap:anywhere; }
  .row { display:flex; gap:5px 14px; align-items:center; flex-wrap:wrap; }
  .muted { color:var(--muted); margin-top:4px; }
  button { padding:5px 10px; font-size:13px; }
</style>
