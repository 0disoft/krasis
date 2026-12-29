<script>
  import { waitLabel } from './input-wait.js';
  import { workspaceName,deviceName } from './workspace-profiles.js';
  import { recoveryEvents } from './recovery-progress.js';
  import { readinessView } from './readiness.js';
  let { children, visible, readiness, peer, clipboard, profiles, shortcuts, windowVersion, queue, networkNotice, recoveryNames, t } = $props();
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
  const events = $derived(view ? recoveryEvents(sample.value.progress,now) : []);
  const duration = event => ((event.finished-event.started)/1000).toFixed(2);
  const latest = $derived(events[0]);
  const status = $derived(view?.link ?? (peer?.inputConnected ? 'device_input_connected' : online ? 'device_online' : peer?.lastSeenMillis ? 'ws_offline' : 'ws_unknown'));
</script>
<section aria-labelledby="diagnostic-peer">
  <div class="wave">
    <div>
      <h3 id="diagnostic-peer">{t('local')}{#if peer} ↔ <bdi>{deviceName(peer,profiles)}</bdi>{/if}</h3>
      <strong>{t(peer ? status : 'ws_details')}</strong>
      {#if view && peer}<p>{t(view.here)}</p>{/if}
      {#if networkNotice}<p role="alert">{networkNotice}</p>{/if}
    </div>
    {#if latest?.finished && !latest.stopped}
      <div class="duration">
        {t(latest.initial ? 'connect' : 'rc_history')}
        <b>{duration(latest)} s</b>
      </div>
    {/if}
  </div>
  {@render children()}
  <div class="columns">
    <div>
      <h3>{t('rc_history')}</h3>
      {#each events as event}
        <article class:stopped={event.stopped}>
          <time datetime={new Date(event.started).toISOString()}>{new Date(event.started).toLocaleString()}</time> · {t('rc_attempts').replace('{n}',event.attempts)}
          <div>{event.stopped ? t('rc_stopped') : event.finished ? t(event.initial ? 'rc_connected' : 'rc_restored').replace('{n}',duration(event)) : t('RECONNECTING')}</div>
          {t(event.advice)}{#if event.updated} · {t('rc_saved')}{/if}
        </article>
      {:else}
        <p>{t(view ? 'no_samples' : 'ws_unknown')}</p>
      {/each}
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
      </dl>
    </div>
    <div>
      <h3>{t('ws_details')}</h3>
      {#if view && peer}
        <table>
          <thead><tr><td></td><th scope="col">{t('local')}</th><th scope="col"><bdi>{deviceName(peer,profiles)}</bdi></th></tr></thead>
          <tbody>
            <tr><th scope="row">{t('ws_input')}</th><td>{t(view.local)} · {t(view.here)}</td><td>{view.missing ? peer.alias : t(view.remote)} · {t(view.there)}</td></tr>
            {#if clipboard.code === 'ok' && clipboard.peer === id}
              <tr><th scope="row">{t('clipboard_access_label')}</th><td>{t(view.clipboardLocal)}</td><td>{t(view.clipboardPeer)}</td></tr>
            {/if}
          </tbody>
        </table>
      {/if}
      <dl>
    {#if view}
      {#if peer && view.group}
        {@const group = view.group}
        <dt>{t('rd_group')}</dt>
        <dd><bdi>{deviceName(peer,profiles)}</bdi> · {t(group.label)}<br />
          <code>{group.id}</code><br />{t('rd_group_term').replace('{n}',group.floor).replace('{r}',group.revision)}
        </dd>
      {/if}
      <dt>{t('rd_saved')}</dt><dd>{t(view.saved)}{view.vote ? ' · '+t('rd_vote') : ''}</dd>
      {#if peer}
        <dt>{t('ws_input')}</dt><dd>{t(view.link)}</dd>
        {#if view.edge}<dt>{t('placement_settings')}</dt><dd>{t(view.edge)}</dd>{/if}
        <dt>{t('rd_seen')}</dt><dd>{view.seen ? new Date(view.seen).toLocaleString() : t('ws_unknown')}{view.seen && !view.fresh ? ' · '+t('rd_expired') : ''}</dd>
      {/if}
    {:else if visible && readiness && sample?.value?.saved}
      <dt>{t('rd_saved')}</dt><dd>{t('diag_unavailable')}</dd>
      {#if peer}<dt>{t('ws_input')}</dt><dd>{t('ws_unknown')}</dd>{/if}
    {:else if peer}
      <dt>{t('ws_input')}</dt><dd>{t(peer.inputConnected ? 'device_input_connected' : online ? 'device_online' : peer.lastSeenMillis ? 'ws_offline' : 'ws_unknown')}</dd>
    {/if}
    {#if peer}
      <dt>{t('clipboard')}</dt><dd>{t(clipboard.code !== 'ok' ? 'ws_unknown' : clipboard.peer === id ? 'clipboard_enabled' : 'clipboard_disabled')}</dd>
      <dt>{t('device_files')}</dt><dd>{view?.fileLink ? t(view.fileLink) : t('feature_' + (view && !view.fresh ? 'unknown' : report?.files ?? 'unknown'))}</dd>
      {#if queue?.peer === id}
        <dt>{t('device_file_queue')}</dt><dd>{(queue.items ?? []).filter(v => v.state === 'COMPLETED').length} / {queue.items?.length ?? 0}</dd>
      {/if}
    {/if}
      </dl>
    </div>
  </div>
</section>
<style>
  .wave { display:flex; justify-content:space-between; align-items:center; gap:16px; flex-wrap:wrap; padding:20px 22px; margin-inline:-22px; background:linear-gradient(90deg,#141629eb,#15163385),center / cover url('./assets/workspace-wave.svg'); }
  .wave strong,.duration b { display:block; font-size:clamp(24px,3vw,32px); letter-spacing:-.04em; margin-top:4px; }
  .wave h3,.wave p,.duration { font-size:14px; color:#f1edff; }
  .duration b { font-size:40px; font-variant-numeric:tabular-nums; }
  table { width:100%; table-layout:fixed; border-collapse:collapse; font-size:13px; margin-top:10px; }
  th,td { text-align:start; padding:8px 6px; border-bottom:1px solid var(--line); vertical-align:top; }
  tbody th { color:var(--muted); font-weight:400; }
  .columns { display:grid; gap:20px; margin-block:18px; }
  @media(min-width:820px) {
    .columns { grid-template-columns:repeat(2,minmax(0,1fr)); }
    .columns>div+div { border-inline-start:1px solid var(--line); padding-inline-start:20px; }
  }
  article { border-inline-start:2px solid #9383c2; padding-inline-start:12px; margin-block:12px; font-size:13px; line-height:1.7; color:var(--muted); }
  article.stopped { border-color:#ffbf81; }
  article div { color:white; font-weight:600; }
  section { overflow-wrap:anywhere; }
  h3 { font-size:15px; margin:0; color:#dfd1ff; }
  dl { display:grid; grid-template-columns: minmax(115px,34%) minmax(0,1fr); gap:9px 12px; font-size:13px }
  dd span { display:inline-block; margin-inline-start:8px; }
  dt { color:var(--muted) }
  dd { margin:0; font-variant-numeric:tabular-nums; }
</style>
