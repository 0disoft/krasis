<script>
  import { workspaceName,deviceName } from './workspace-profiles.js';
  let { peer, clipboard, profiles, shortcuts, windowVersion, queue, networkNotice, recoveryNames, t } = $props();
  let open = $state(false), report = $state.raw();
  let timing = $state.raw();
  $effect(() => {
    if (!open || !recoveryNames) return;
    let active = true;
    timing = undefined;
    recoveryNames.timings().then(v => { if (active) timing = v; }).catch(() => {});
    return () => { active = false; };
  });
  const id = $derived(peer?.fingerprint);
  const online = $derived(peer?.online === true);
  $effect(() => {
    report = undefined;
    if (!open || !id || !online || !recoveryNames) return;
    let active = true;
    recoveryNames.features(id).then(value => { if (active) report = value; }).catch(() => {});
    return () => { active = false; };
  });
</script>
<details bind:open>
  <summary>{t('ws_details')} · <bdi>{peer ? deviceName(peer,profiles) : t('local')}</bdi></summary>
  <dl>
    <dt>{t('overview_agent')}</dt><dd>{windowVersion || t('ws_unknown')}</dd>
    <dt>{t('workspace_profile_active')}</dt><dd>{profiles ? workspaceName(profiles,profiles.active,t) : t('ws_unknown')}</dd>
    <dt>{t('keys_title')}</dt><dd>{shortcuts.only ? t('shortcut_mode') : Object.keys(shortcuts.keys ?? {}).length}</dd>
    <dt>{t('grant_timing')}</dt><dd>
      {#if timing?.count}
        n = {timing.count}
        {#each [50,95,99] as p}
          <br />p{p} · {(timing['p'+p+'Micros']/1000).toFixed(2)} ms
        {/each}
      {:else}{t('ws_unknown')}{/if}
    </dd>
    {#if peer}
      <dt>{t('ws_input')}</dt><dd>{t(peer.inputConnected ? 'device_input_connected' : online ? 'device_online' : peer.lastSeenMillis ? 'ws_offline' : 'ws_unknown')}</dd>
      <dt>{t('clipboard')}</dt><dd>{t(clipboard.code !== 'ok' ? 'ws_unknown' : clipboard.peer === id ? 'clipboard_enabled' : 'clipboard_disabled')}</dd>
      <dt>{t('device_files')}</dt><dd>{t('feature_' + (report?.files ?? 'unknown'))}</dd>
      {#if queue?.peer === id}
        <dt>{t('device_file_queue')}</dt><dd>{(queue.items ?? []).filter(v => v.state === 'COMPLETED').length} / {queue.items?.length ?? 0}</dd>
      {/if}
    {/if}
  </dl>
  {#if networkNotice}<p>{networkNotice}</p>{/if}
</details>
<style>
  details { margin:12px 0; border:1px solid var(--line); border-radius:10px; padding:12px; overflow-wrap:anywhere }
  summary { cursor:pointer }
  dl { display:grid; grid-template-columns: 35% 1fr; gap:8px; font-size:13px }
  dt { color:var(--muted) }
  dd { margin:0 }
</style>
