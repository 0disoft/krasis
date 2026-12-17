<script>
  let { peer, t, confirm, busy } = $props();
  let pending = $state(false);
  let message = $state('');
  async function restore() {
    if (pending || busy) return;
    pending = true;
    try {
      message = await confirm(peer.alias, peer.fingerprint) ? 'network_selected' : 'network_selection_unavailable';
    } catch { message = 'network_selection_unavailable'; }
    finally { pending = false; }
  }
</script>
<div class="placement-hint">
  <button disabled={pending || busy} onclick={restore}>{t('confirm_network')}</button>
  {#if message}<span role="status">{t(message)}</span>{/if}
</div>
