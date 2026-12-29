<script>
  import { getContext } from 'svelte';
  import { statusContext } from './status-hub.js';
  const statuses = getContext(statusContext);
  import UpdateHistory from './UpdateHistory.svelte';
  import { updateOverview } from './update-overview.js';
  import UpdateOverview from './UpdateOverview.svelte';
  import { onMount, tick } from 'svelte';
  import PackageUpdate from './PackageUpdate.svelte';
  import { emptyUpdateSettings, emptyUpdateTransfer, transferActive } from './update-settings-bridge.js';
  import { nativeText } from './native-i18n.js';
  import { createOperationGate } from './operation-gate.js';
  let { sessionFingerprint = '', connected = false, clipboardAccess, windowsControls, ubuntu = false, bridge, peers, initialPeer = '', inputBusy = false, locale, progress = '' } = $props();
  let selected = $state('');
  let value = $state(emptyUpdateSettings());
  let busy = $state(false);
  let notice = $state('');
  let sendTrigger = $state.raw();
  let allowTrigger = $state.raw();
  let refreshTrigger = $state.raw();
  let peerSelect = $state.raw();
  let initialFocusPending = true;
  let sendConfirmation = $state.raw();
  let allowConfirmation = $state.raw();
  let confirmingSend = $state(false);
  let confirmingAllow = $state(false);
  let sendPeer = $state('');
  let transfer = $state(emptyUpdateTransfer());
  let consentPeer = $state('');
  let disposed = false;
  const operation = createOperationGate(value => { if (!disposed) busy = value; });
  const t = key => nativeText(locale, key);
  const current = $derived(value.peer === selected ? value : emptyUpdateSettings(selected));
  let now = $state(Date.now());
  const overview = $derived(updateOverview(current, connected ? sessionFingerprint : '', now, sessionFingerprint));
  // Fresh capability hints can identify the distribution route before the
  // legacy version poll. Send authority still comes from update inspection.
  const selectedPeer = $derived(peers.find(peer => peer.fingerprint === selected));
  const peerUsesAPT = $derived(selectedPeer?.releaseUpdates === 'APT' || current.peerUpdateChannel === 'APT');
  const job = $derived(transfer.peer === selected ? transfer : emptyUpdateTransfer(selected));
  const sendReady = $derived(!peerUsesAPT && !!selected && !!bridge && !inputBusy && current.appGeneration > 0 && current.localGeneration === current.appGeneration && current.peerState === 'ONLINE' && current.comparison === 'LOCAL_NEWER' && current.remotePermission === 'ALLOWED' && !transferActive(job.state));
  const canSend = $derived(sendReady && !busy);
  const selectedName = $derived(selectedPeer?.alias ?? '');
  const permissionText = permission => t(permission === 'ALLOWED' ? 'upd_allowed' : permission === 'DENIED' ? 'upd_denied' : 'upd_permission_unknown');
  const version = (generation, build) => generation ? `g${generation} · ${build ? build === 'development' ? build : build.slice(0,8) : t('upd_version_unknown')}` : t('upd_version_unknown');
  $effect(() => {
    if (busy || !initialFocusPending || !peerSelect) return;
    const dialog = peerSelect.closest('dialog');
    if (!dialog?.open) return;
    initialFocusPending = false;
    const close = dialog.querySelector('.dlg-foot button');
    if (document.activeElement === close || document.activeElement === dialog) peerSelect.focus();
  });
  $effect(() => {
    if (!peers.some(peer => peer.fingerprint === selected)) selected = (peers.find(peer => peer.fingerprint === initialPeer) ?? peers[0])?.fingerprint ?? '';
  });
  async function run(action = 'status', peer = selected, background = false) {
    if (!bridge || !peer || busy || inputBusy || disposed) return;
    await operation(async () => {
      if (disposed || selected !== peer || inputBusy) return;
      if (action !== 'status') notice = '';
      const result = await (action === 'status' ? bridge.status(peer) : bridge.permit(peer, action === 'allow'));
      if (disposed || selected !== peer) return;
      now = Date.now();
      value = result;
      if (action === 'status' && !ubuntu) {
        const next = await bridge.transfer(peer);
        if (!disposed && selected === peer) transfer = next;
      }
      if (action !== 'status') notice = 'upd_' + result.code;
    }, background);
  }
  function choose() { confirmingSend = false; confirmingAllow = false; value = emptyUpdateSettings(selected); transfer = emptyUpdateTransfer(selected); notice = ''; void run(); }
  async function requestSend() { sendPeer = selected; confirmingAllow = false; confirmingSend = true; await tick(); sendConfirmation?.querySelector('button')?.focus(); }
  async function cancelSend() { confirmingSend = false; await tick(); sendTrigger?.focus(); }
  async function confirmSend() {
    const peer = sendPeer;
    if (!canSend || selected !== peer || !peers.some(p => p.fingerprint === peer)) return;
    confirmingSend = false;
    await operation(async () => {
      if (disposed || selected !== peer || !sendReady) return;
      transfer = emptyUpdateTransfer(peer,'PREPARING');
      const next = await bridge.send(peer);
      if (!disposed && selected === peer) transfer = next;
    });
    if (!disposed) { await tick(); peerSelect?.focus(); }
  }
  async function requestAllow() { consentPeer = selected; confirmingSend = false; confirmingAllow = true; await tick(); allowConfirmation?.querySelector('button')?.focus(); }
  async function cancelAllow() { confirmingAllow = false; await tick(); allowTrigger?.focus(); }
  async function confirmAllow() {
    if (busy || consentPeer !== selected || !peers.some(peer => peer.fingerprint === consentPeer)) return;
    confirmingAllow = false;
    if (current.permission !== 'ALLOWED') await run('allow', consentPeer);
    await tick();
    if (refreshTrigger?.getClientRects().length) refreshTrigger.focus();
    else peerSelect?.focus();
  }
  onMount(() => {
    const clock = setInterval(() => now = Date.now(), 1000);
    const unsubscribe = statuses.subscribe('update-settings', {
      interval: () => 1500,
      read: () => run('status', selected, true),
    });
    return () => { disposed = true; clearInterval(clock); unsubscribe(); };
  });
</script>

<div class="dlg-head">
  <h2 id="update-settings-title">{t('upd_title')}</h2>
  <label>{t('peer')}
    <select bind:this={peerSelect} bind:value={selected} onchange={choose} disabled={busy || inputBusy}>
      <option value="">{t('choose')}</option>
      {#each peers as peer (peer.fingerprint)}<option value={peer.fingerprint}>{peer.alias}</option>{/each}
    </select>
  </label>
</div>
<div class="dlg-body">
  <section class="upd-send" aria-label={t('upd_send')}>
    <div class="update-overview">
    <div class="local-actions">
      <h3>{t('local')}</h3>
    {#if ubuntu}
      {#if !current.localDesktop}<p>{t('upd_platform_routes')}</p>{/if}
      <PackageUpdate device={overview.local} {locale} {progress} />
    {:else}
      <div class="upd-send-row">{@render windowsControls?.(!!progress || (!!overview.local.report && overview.local.state !== 'UNKNOWN'))}</div>
      {#if progress}<p class="update-progress" role="status">{progress}</p>{/if}
    {/if}
      {#if !ubuntu && peerUsesAPT}<p class="apt-note" role="status">{t('upd_peer_apt')}</p>{/if}
    </div>
    <div><UpdateOverview {overview} {locale} {current} {selectedName} {t} /></div>
    </div>
    {#if current.appGeneration && current.localGeneration && current.appGeneration !== current.localGeneration}<p role="status">{t('upd_agent_mismatch')}</p>{/if}
    {#if !ubuntu && !peerUsesAPT}
    <p role="status">{#if current.peerState === 'ONLINE'}{t('upd_comparison_' + current.comparison)}{:else}{t('upd_' + current.peerState.toLowerCase())} {t('upd_receiver_required')}{/if}</p>
    {#if current.peerState === 'ONLINE' && current.comparison === 'LOCAL_NEWER' && current.remotePermission !== 'ALLOWED'}<p class="upd-blocked" role="status">{t(current.remotePermission === 'DENIED' ? 'upd_remote_denied' : 'upd_remote_unknown')}</p>{/if}
    {#if !confirmingSend}
      <div class="upd-send-row">
        <button bind:this={sendTrigger} class="primary" disabled={!canSend || confirmingAllow} onclick={requestSend}>{t(current.peerState === 'ONLINE' && current.comparison === 'SAME_BUILD' ? 'upd_current' : 'upd_send')}</button>
      </div>
    {/if}
    {#if confirmingSend}
      <section class="upd-confirm" aria-labelledby="send-update-title" bind:this={sendConfirmation}>
        <h3 id="send-update-title">{t('upd_send_confirm_title')}</h3>
        <p>{selectedName}</p><p>{t('upd_send_confirm')}</p>
        <div class="pair-actions"><button onclick={cancelSend}>{t('cancel')}</button><button class="primary" disabled={!canSend || sendPeer !== selected} onclick={confirmSend}>{t('upd_send_confirm_action')}</button></div>
      </section>
    {/if}
    {#if job.state !== 'IDLE'}<p class="upd-job" role="status" aria-live="polite">{t('upd_state_' + job.state)}{#if job.state === 'SENDING' && job.total > 0} · {Math.floor(job.bytes*100/job.total)}%{/if}</p>{/if}
    {#if job.state === 'SENDING' && job.total > 0}<div class="upd-job"><progress value={job.bytes} max={job.total} aria-label={t('upd_send')}>{Math.floor(job.bytes*100/job.total)}%</progress></div>{/if}
    {/if}
  </section>
    {#if !ubuntu}<section aria-label={t('upd_permission')}>
    <div class="upd-permission-head"><h3>{t('upd_permission')}</h3><span>{permissionText(current.permission)}</span></div>
    {#if !peerUsesAPT}<p>{t('upd_remote_permission')}: {permissionText(current.remotePermission)}</p>{/if}
    <div class="pair-actions">
      <button bind:this={refreshTrigger} disabled={!selected || busy || inputBusy || !bridge} onclick={() => run()}>{t('upd_refresh')}</button>
      <button bind:this={allowTrigger} disabled={!selected || busy || inputBusy || !bridge || current.permission === 'ALLOWED' || confirmingSend || confirmingAllow} onclick={requestAllow}>{t('upd_allow')}</button>
      <button disabled={!selected || busy || inputBusy || !bridge || current.permission === 'DENIED'} onclick={() => run('deny')}>{t('upd_deny')}</button>
    </div>
    {#if confirmingAllow}
      <section class="upd-confirm" aria-labelledby="update-consent-title" bind:this={allowConfirmation}>
        <h3 id="update-consent-title">{t('upd_consent_title')}</h3>
        <p>{selectedName}</p><p>{t('upd_consent')}</p>
        <div class="pair-actions"><button onclick={cancelAllow}>{t('cancel')}</button><button disabled={busy || consentPeer !== selected || current.permission === 'ALLOWED'} onclick={confirmAllow}>{t('upd_confirm')}</button></div>
      </section>
    {/if}
  </section>{/if}
  {#if notice || current.code !== 'ok'}<p role="status">{notice ? t(notice) : t('upd_' + current.code)}</p>{/if}
  <UpdateHistory {overview} {selectedName} {locale} {ubuntu} {clipboardAccess} {progress} />
  <section class="upd-details">
    <h3>{t('upd_details')}</h3>
    <div class="upd-builds">
      <p><strong>{t('upd_local_version')}</strong> {version(current.localGeneration,current.localBuild)}</p>
      <p><strong>{t('upd_peer_version')}</strong> {version(current.peerGeneration,current.peerBuild)}</p>
      {#if job.generation}<p>{t('upd_bundle_version')}: {version(job.generation,job.build)}</p>{/if}
    </div>
  </section>
</div>
<style>
  .dlg-head { display:flex; align-items:center; justify-content:space-between; gap:16px; }
  .dlg-head label { min-width:0; display:flex; align-items:center; gap:10px; font-size:13px; color:var(--muted); }
  .dlg-head select { min-width:0; max-width: min(320px,42vw); color:#f3f3fc; text-overflow:ellipsis; padding:6px 10px; }
  .dlg-head h2 { flex-shrink:0; }
  .upd-send { margin-bottom:14px; }
  .upd-send :global(table) { margin-top:12px; }
  @media(min-width:880px) {
    .update-overview { display:grid; grid-template-columns:minmax(230px,30%) minmax(0,1fr); gap:20px; }
    .update-overview :global(table) { margin-top:0; }
    .local-actions { border-inline-end:1px solid var(--line); padding-inline-end:18px; }
    .local-actions :global(button) { width:100%; overflow-wrap:anywhere; }
  }
  .upd-send-row { margin-top:0; font-size:13px; }
  .upd-permission-head { padding-top:16px; border-top:1px solid var(--line); }
  .upd-send p { font-size:13px; }
  .update-progress { margin:8px 0; color:#e5defb; line-height:1.55; text-wrap:pretty; }
  .apt-note { margin:14px 0 0; padding-top:12px; border-top:1px solid var(--line); }
  .local-actions h3 { margin:0 0 10px; font-size:14px; }
  .local-actions :global([role=status]) { font-size:13px; overflow-wrap:anywhere; }
  .local-actions :global(button:first-child) { color:white; background:#373a48; }
  .local-actions :global(button:first-child:hover:not(:disabled)) { background:#484d60; }
  .upd-details { border-top:1px solid var(--line); padding-top:12px; }
  .upd-details h3 { margin:0; color:var(--muted); font-size:13px; }
  .upd-builds { display:flex; flex-wrap:wrap; gap:0 24px; overflow-wrap:anywhere; font-size:12px; color:var(--muted); }
  .upd-builds p { margin:6px 0; }
  .upd-builds strong { font-weight:500; margin-right:8px; }
  .upd-permission-head { display:flex; align-items:center; justify-content:space-between; gap:12px; }
  .upd-permission-head h3 { font-size:14px; margin:0; }
  .upd-permission-head span { color:var(--muted); font-size:12px; }
  .upd-blocked { color:var(--warning, #f4bd70); }
  .upd-confirm { margin-top: 12px; padding-top: 12px; border-top: 1px solid var(--line); }
</style>
