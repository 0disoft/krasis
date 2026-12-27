<script>
  import { waitLabel } from './input-wait.js';
  import { workspaceName,deviceName } from './workspace-profiles.js';
  import { recoveryEvents } from './recovery-progress.js';
  import { readinessView } from './readiness.js';
  let { visible, readiness, peer, clipboard, profiles, shortcuts, windowVersion, queue, networkNotice, recoveryNames, t } = $props();
  let report = $state.raw();
  let timing = $state.raw(), wait = $state.raw();
  $effect(() => {
    if (!visible || !recoveryNames) return;
    let active = true;
    timing = wait = undefined;
    recoveryNames.inputWait?.().then(v => { if (active) wait = v; }).catch(() => {});
    recoveryNames.timings().then(v => { if (active) timing = v; }).catch(() => {});
    return () => { active = false; };
  });
  const id = $derived(peer?.fingerprint);
  let sample = $state.raw(), now = $state(0);
  const view = $derived(sample && sample.id === id ? readinessView(sample.value,now,sample.started) : null);
  $effect(() => {
    const read = readiness, selected = id;
    sample = undefined;
    if (!visible || !read) return;
    let active = true, retry;
    const tick = () => { now = Date.now(); };
    tick();
    const clock = setInterval(tick, 1000);
    async function poll() {
      const started = Date.now();
      let value;
      try { value = await read(selected ?? ''); } catch { /* Older hosts have no summary. */ }
      if (!active) return;
      tick();
      sample = {id:selected, value, started};
      retry = setTimeout(poll, 2000);
    }
    void poll();
    return () => { active = false; clearInterval(clock); clearTimeout(retry); };
  });
  const online = $derived(peer?.online === true);
  $effect(() => {
    report = undefined;
    if (!visible || !id || !online || !recoveryNames) return;
    let active = true;
    recoveryNames.features(id).then(value => { if (active) report = value; }).catch(() => {});
    return () => { active = false; };
  });
</script>
<section aria-labelledby="diagnostic-peer">
  <h3 id="diagnostic-peer">{t('ws_details')} · <bdi>{peer ? deviceName(peer,profiles) : t('local')}</bdi></h3>
  <dl>
    <dt>{t('upd_app_version')}</dt><dd>{windowVersion || t('ws_unknown')}</dd>
    <dt>{t('workspace_profile_active')}</dt><dd>{profiles ? workspaceName(profiles,profiles.active,t) : t('ws_unknown')}</dd>
    <dt>{t('keys_title')}</dt><dd>{shortcuts.only ? t('shortcut_mode') : Object.keys(shortcuts.keys ?? {}).length}</dd>
    <dt>{t('grant_timing')}</dt><dd>
      {#if timing?.count}
        n = {timing.count}
        {#each [50,95,99] as p}
          <span>p{p} · {(timing['p'+p+'Micros']/1000).toFixed(2)} ms</span>
        {/each}
      {:else}{t(timing?.count === 0 ? 'no_samples' : 'ws_unknown')}{/if}
    </dd>
    <dt>{t('input_wait')}</dt><dd>
      {#if wait?.count}
        n = {wait.count}
        <span>p95 {waitLabel(wait.p95CapMicros)}</span>
        <span>p99 {waitLabel(wait.p99CapMicros)}</span>
      {:else}{t(wait?.count === 0 ? 'no_samples' : 'ws_unknown')}{/if}
    </dd>
    {#if view}
      {#if peer && view.group}
        {@const group = view.group}
        <dt>{t('rd_group')}</dt>
        <dd><bdi>{deviceName(peer,profiles)}</bdi> · {t(group.label)}<br />
          <code>{group.id}</code><br />{t('rd_group_term').replace('{n}',group.floor).replace('{r}',group.revision)}
        </dd>
      {/if}
      {#each recoveryEvents(sample.value.progress,now) as event}
        <dt>{t('rc_history')}</dt>
        <dd>{new Date(event.started).toLocaleString()} · {t('rc_attempts').replace('{n}', event.attempts)}<br />
          {t(event.advice)}<br />
          {event.stopped ? t('rc_stopped') : event.finished ? t(event.initial ? 'rc_connected' : 'rc_restored').replace('{n}',event.seconds) : t('RECONNECTING')}
          {#if event.updated} · {t('rc_saved')}{/if}
        </dd>
      {/each}
      <dt>{t('rd_saved')}</dt><dd>{t(view.saved)}{view.vote ? ' · '+t('rd_vote') : ''}</dd>
      {#if peer}
        <dt>{t('ws_input')}</dt><dd>{t(view.link)}</dd>
        {#if view.edge}<dt>{t('placement_settings')}</dt><dd>{t(view.edge)}</dd>{/if}
        <dt>{t('rd_seen')}</dt><dd>{view.seen ? new Date(view.seen).toLocaleString() : t('ws_unknown')}{view.seen && !view.fresh ? ' · '+t('rd_expired') : ''}</dd>
        <dt>{t('local')}</dt><dd>{t(view.local)} · {t(view.here)}</dd>
        <dt>{t('peer')}</dt><dd>{view.missing ? peer.alias : t(view.remote)} · {t(view.there)}</dd>
      {/if}
    {:else if visible && readiness && sample?.value?.saved}
      <dt>{t('rd_saved')}</dt><dd>{t('diag_unavailable')}</dd>
      {#if peer}<dt>{t('ws_input')}</dt><dd>{t('ws_unknown')}</dd>{/if}
    {:else if peer}
      <dt>{t('ws_input')}</dt><dd>{t(peer.inputConnected ? 'device_input_connected' : online ? 'device_online' : peer.lastSeenMillis ? 'ws_offline' : 'ws_unknown')}</dd>
    {/if}
    {#if peer}
      <dt>{t('clipboard')}</dt><dd>{t(clipboard.code !== 'ok' ? 'ws_unknown' : clipboard.peer === id ? 'clipboard_enabled' : 'clipboard_disabled')}</dd>
      {#if view && clipboard.code === 'ok' && clipboard.peer === id}
        <dt>{t('clipboard_access_label')}</dt>
        <dd>{t('clipboard_access_local')} · {t(view.clipboardLocal)}<br />{t('clipboard_access_peer')} · {t(view.clipboardPeer)}</dd>
      {/if}
      <dt>{t('device_files')}</dt><dd>{view?.fileLink ? t(view.fileLink) : t('feature_' + (view && !view.fresh ? 'unknown' : report?.files ?? 'unknown'))}</dd>
      {#if queue?.peer === id}
        <dt>{t('device_file_queue')}</dt><dd>{(queue.items ?? []).filter(v => v.state === 'COMPLETED').length} / {queue.items?.length ?? 0}</dd>
      {/if}
    {/if}
  </dl>
  {#if networkNotice}<p>{networkNotice}</p>{/if}
</section>
<style>
  section { overflow-wrap:anywhere; }
  h3 { font-size:15px; margin:0; color:#dfd1ff; }
  dl { display:grid; grid-template-columns: minmax(115px,34%) minmax(0,1fr); gap:9px 12px; font-size:13px }
  dd span { display:inline-block; margin-inline-start:8px; }
  dt { color:var(--muted) }
  dd { margin:0; font-variant-numeric:tabular-nums; }
</style>
