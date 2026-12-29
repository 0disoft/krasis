<script>
  import Icon from './Icon.svelte';
  import PeerOptions from './PeerOptions.svelte';
  import PeerAppButton from './PeerAppButton.svelte';
  let { t, locale, linux, displayPeers, snapshot, busy, switchBusy, selected, selectedPeer, appOpenBridge, onSelection, addDevice, connectionBadge, available, run, pairingBusy, placementNotice, canRetryPermission, canDisconnect } = $props();
</script>

<section class="workspace-toolbar" aria-label={t('devices')}>
    <div class="device-controls">
      <label class="device-select">{t('peer')}<select title={displayPeers.find(p => p.fingerprint === selected)?.alias} bind:value={() => selected, onSelection} disabled={busy || switchBusy || snapshot.state !== 'LOCAL'}><option value="">{t('choose')}</option><PeerOptions peers={displayPeers} /></select></label>
      <span class="connection" class:fault={connectionBadge !== 'CONNECTED'} role="status" aria-atomic="true"><span class="status-dot"></span>{t(connectionBadge)}</span>
{#if !linux}      {#key selectedPeer?.fingerprint}<PeerAppButton bridge={appOpenBridge} peer={selectedPeer} {locale} compact />{/key}{/if}
    </div>
    <div class="connection-controls">
      {#if snapshot.peers.length}<button class="add-device" aria-label={t('addDevice')} title={t('addDevice')} aria-haspopup="dialog" onclick={addDevice}><Icon name="plus" size={18} /><span>{t('addDevice')}</span></button>{/if}
    <button class="icon-button" aria-label={t('refresh')} title={t('refresh')} disabled={busy || !available} onclick={() => run('recheck')}><Icon name="arrows-clockwise" size={18} /></button>
    {#if snapshot.state === 'LOCAL'}
      <button class="primary" disabled={busy || switchBusy || !selectedPeer || pairingBusy || !!placementNotice} onclick={() => run('connect')}>{t(canRetryPermission ? 'input_permission_retry' : 'connect')}</button>
    {:else if snapshot.state === 'FAULTED' || snapshot.state === 'UNKNOWN'}
      <button disabled={busy || !available} onclick={() => run('restart')}>{t('restart')}</button>
    {:else}
      <button disabled={busy || !canDisconnect} onclick={() => run('disconnect')}>{t(snapshot.state === 'CONNECTING' || snapshot.state === 'RECONNECTING' ? 'cancelConnection' : 'disconnect')}</button>
    {/if}
    </div>
  </section>
<style>
  .workspace-toolbar { display:flex; align-items:center; justify-content:space-between; gap:16px; }
  .device-controls, .connection-controls { display:flex; align-items:center; gap:8px; min-width:0; }
  .device-controls { flex:1; }
  .connection-controls { flex-shrink:0; }
  .device-select { display:flex; align-items:center; gap:10px; min-width:0; white-space:nowrap; color:var(--muted); font-size:13px; }
  .device-select select { width:clamp(140px,22vw,260px); font-size:15px; min-width:0; font-weight:600; }
  .device-select select:disabled { opacity:1; color:#f3f3fb; -webkit-text-fill-color:currentColor; appearance:none; border:0; background:transparent; padding-inline:0; width:auto; field-sizing:content; max-width:min(40vw,460px); text-overflow:ellipsis; }
  .connection:not(.fault) { color:#83e5ba; }
  .icon-button,.add-device { background:transparent; color:#d3d4e2; }
  button { font-size:14px; min-height:36px; padding:8px 12px; }
  .icon-button { width:36px; padding:0; flex-shrink:0; }
  .add-device { white-space:nowrap; gap:6px; }
  .connection { gap:7px; font-size:13px; white-space:nowrap; padding-inline:8px; }
  .status-dot { width:8px; height:8px; }

  .connection.fault { color:#ffd394; }
  .connection-controls button.primary:not(:hover) { background:#c9b6ff; color:#21192e; }
  .connection-controls button { white-space:nowrap; }
  @media(max-width:880px) {
    .device-select select:disabled { max-width:40vw; }
    .add-device span { display:none; }
    .workspace-toolbar { gap:8px; }
    .device-controls,.connection-controls,.device-select { gap:6px; }
    button,select { padding:6px 9px; font-size:13px; }
    .connection { padding-inline:0; gap:5px; font-size:12px; }
  }
  @media(max-width:650px) {
    .device-select { font-size:0; gap:0; }
    .device-select select { width:120px; }
    .connection-controls { flex-shrink:1; }
    .connection-controls button { white-space:normal; }
  }
</style>
