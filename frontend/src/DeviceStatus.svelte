<script>
  import { largeSupport } from './device-compatibility.js';
  import { getContext } from 'svelte';
  import { statusContext } from './status-hub.js';
  const statuses = getContext(statusContext);
  import { deviceName } from './workspace-profiles.js';
  import RecoveryName from "./RecoveryName.svelte";
  let { monitors, recoveryNames, peer, profiles, clipboard, inspect, t } = $props();
  let open = $state(false);
  let report = $state.raw();
  let monitor = $state('unavailable');
  $effect(() => {
    monitor = 'unavailable';
    if (!open || !monitors) return;
    return statuses.subscribe('monitor-preview', {
      interval: () => 30000,
      read: () => monitors.load('LEFT'),
      apply: value => { monitor = value; },
      failed: () => { monitor = 'unavailable'; },
    });
  });
  let version = $state(0);
  const id = $derived(peer.fingerprint);
  const online = $derived(peer.online === true);
  const unknown = $derived(t('ws_unknown'));
  const features = $derived(online ? [
    peer.verticalLayout && t('ws_vertical'),
    peer.overlapAvailable && t('ws_overlap'), peer.deviceFiles && t('device_files_supported'),
    peer.releaseUpdates === 'APT' && 'APT'
  ].filter(Boolean) : []);
  $effect(() => {
    const fp = id;
    report = undefined;
    if (!open || !online || !recoveryNames) return;
    return statuses.subscribe('peer-features:'+fp, {
      interval: () => 6000,
      read: () => recoveryNames.features(fp),
      apply: value => { report = value?.schema === 'krasis.features/v1' ? value : undefined; },
      failed: () => { report = undefined; },
    });
  });
  $effect(() => {
    const fp = id;
    version = 0;
    if (!open || !online || !inspect) return;
    return statuses.subscribe('peer-version:'+fp, {
      interval: () => 6000,
      read: () => inspect(fp),
      apply: v => { version = v.peer === fp && v.peerState === 'ONLINE' ? v.peerGeneration : 0; },
      failed: () => { version = 0; },
    });
  });
</script>

<details bind:open>
  <summary aria-label={t('ws_details') + ' · ' + deviceName(peer,profiles)}>{t('ws_details')}</summary>
  {#if open}
  {#each [
    [t('overview_agent'), [peer.platform, version && online ? 'g'+version : ''].filter(Boolean).join(' · ') || unknown],
    [t('ws_input'), peer.inputConnected ? t('device_input_connected') : peer.lastSeenMillis ? t('ws_disconnected') : unknown],
    [t('clipboard'), clipboard?.code === 'ok' ? t(clipboard.peer === id ? 'clipboard_enabled' : 'clipboard_disabled') : unknown],
    [t('device_files'), online && peer.deviceFiles ? t('device_files_supported') : unknown],
    [t('ws_image'), online && peer.imageClipboard ? t('cap_yes') : unknown],
    [t('cap_large'), largeSupport(online,report,t)],
    [t('cap_monitor'), monitor === 'disabled' ? t('cap_disabled') : monitor === 'unavailable' ? unknown : t('cap_preview')],
    [t('ws_features'), features.join(' · ') || unknown],
  ] as row}
    <div><span>{row[0]}</span><bdi>{row[1]}</bdi></div>
  {/each}
  {#if recoveryNames}
    {#key id}<RecoveryName bridge={recoveryNames} fp={id} {t} />{/key}
  {/if}
  {/if}
</details>
<style>
  details { margin-top:8px; font-size:13px; overflow-wrap:anywhere; }
  summary { cursor:pointer; color:#cdb4ff; }
  div { display:grid; grid-template-columns:36% 1fr; gap:6px; margin-top:5px; }
  span { color:var(--muted); }
</style>
