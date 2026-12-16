<script>
  import Icon from './Icon.svelte';
  import { clipboardAccessNeedsApproval } from './clipboard-bridge.js';
  let { t, clipboardEnabled, clipboardKnown, clipboardAlias, clipboard, clipBusy, selectedPeer, toggleClipboard, canRetryClipboard, retryClipboardPermission, clipboardTransfer, clipboardTransferLabel, clipNotice, clipError = $bindable() } = $props();
</script>

<section class="clipboard-strip" aria-label={t('clipboard')}>
    <div class="clipboard-control">
      <Icon name="clipboard" size={20} />
      <span class="clipboard-label">{t('clipboard')}</span>
      <button type="button" class="switch" role="switch" aria-checked={clipboardEnabled} aria-label={t('clipboard')} aria-describedby="clipboard-state" disabled={clipBusy || !clipboardKnown || (!clipboardEnabled && !selectedPeer)} onclick={toggleClipboard}><span></span></button>
      <span id="clipboard-state" class="utility-state" aria-live="polite">{t(!clipboardKnown ? 'clipboard_unknown' : clipboardEnabled ? 'clipboard_enabled' : 'clipboard_disabled')}{#if clipboardEnabled && clipboard.textOnly} · {t('clipboard_text_session')}{:else if clipboardEnabled && clipboard.scope} · {t(clipboard.scope==='text'?'clipboard_saved_text':'clipboard_saved_images')}{/if}{#if clipboardEnabled && clipboardAlias} · {clipboardAlias}{/if}</span>
    </div>
  {#if clipboardEnabled}
    <div class="clipboard-access" aria-label={t('clipboard_access_label')} role="group">
      <div role="status">
        {#if clipboard.access === 'READY' && clipboard.peerAccess === 'READY'}
          <span class="both-ready">{t('both_access_ready')}</span>
        {:else}
        <span>{t('clipboard_access_local')} · {t('clipboard_access_' + (clipboard.access ?? 'UNKNOWN'))}</span>
        <span>{t('clipboard_access_peer')} · {t('clipboard_access_' + (clipboard.peerAccess ?? 'UNKNOWN'))}</span>
        {/if}
        {#if clipboardAccessNeedsApproval(clipboard.peerAccess)}<p>{t('clipboard_retry_on_peer')}</p>{/if}
      </div>
      {#if canRetryClipboard}
        <button type="button" disabled={clipBusy} onclick={retryClipboardPermission}>{t('clipboard_retry_permission')}</button>
      {/if}
    </div>
  {/if}
  {#if clipboardTransfer && (clipboardTransfer.format!=='files' || ['PREPARING','QUEUED','SENDING','RECEIVING','READY','FAILED'].includes(clipboardTransfer.state))}
    <p class="transfer-notice" class:failed={clipboardTransfer.state==='FAILED'} role="status"><strong>{t('clipboard_transfer_label')}</strong> · {clipboardTransferLabel}{#if ['SENDING', 'RECEIVING'].includes(clipboardTransfer.state) && clipboardTransfer.total > 0} · {Math.floor(clipboardTransfer.bytes * 100 / clipboardTransfer.total)}%{/if}</p>
  {/if}
  {#if clipNotice}<p class="transfer-notice" role="alert" tabindex="-1" bind:this={clipError}>{t(clipNotice)}</p>{/if}
</section>
<style>
  .clipboard-control { display:flex; align-items:center; gap:10px; min-width:0; }
  .clipboard-label { font-size:14px; font-weight:600; white-space:nowrap; }
  .utility-state { font-size:12px; }
  .clipboard-control .switch { flex:0 0 50px; width:50px; margin:0; padding:0; min-height:36px; height:36px; }
  .switch::before { width:42px; height:26px; top:5px; }
  .switch span { width:20px; height:20px; top:8px; }
  .switch[aria-checked=true] span { transform:translateX(16px); }
  .clipboard-access { display:flex; flex-wrap:wrap; align-items:center; gap:8px 14px; margin-top:8px; font-size:13px; color:var(--muted); }
  .clipboard-access [role="status"] { display:flex; flex-wrap:wrap; gap:4px 14px; }
  .clipboard-access p { flex-basis:100%; margin:0; }
  .clipboard-access button { min-height:30px; padding:3px 8px; font-size:inherit; }

  .clipboard-strip { display:flex; gap:2px 12px; align-items:center; flex-wrap:wrap; max-height:22dvh; overflow:auto; padding:0 4px; }
  .clipboard-control { flex:1 1 200px; }
  .clipboard-access { margin:0; font-size:12px; }
  .clipboard-access [role=status] { align-items:center; }
  .both-ready::before { content:''; display:inline-block; width:7px; height:7px; background:#6de4b6; border-radius:50%; margin-right:7px; }
  .transfer-notice { flex-basis:100%; margin:0; font-size:12px; overflow-wrap:anywhere; }
  .transfer-notice.failed { color:#ffb7b7; font-weight:600; }
  .switch:focus-visible {outline-offset:-2px;}
</style>
