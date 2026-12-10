<script>
  import { onMount } from 'svelte';

  let { peers, canEdit, read, save, t } = $props();
  let loaded = $state(false);
  let saving = $state(false);
  let status = $state('');
  let saved = $state({});
  let first = $state('');
  let second = $state('');
  const editable = $derived(canEdit && loaded && !saving);
  const edges = { LEFT: 'left', RIGHT: 'right', TOP: 'above', BOTTOM: 'below' };
  const codes = new Set(['preview_unsupported', 'preview_upgrade', 'preview_missing_layout', 'preview_same_edge',
    'preview_disconnect_first', 'unavailable']);

  function apply(result) {
    saved = result;
    first = result.layout?.first ?? '';
    second = result.layout?.second ?? '';
    status = result.code;
  }

  onMount(() => {
    let current = true;
    read().then(result => {
      if (current) apply(result);
    }).catch(() => {
      if (current) status = 'unavailable';
    }).finally(() => {
      if (current) loaded = true;
    });
    return () => { current = false; };
  });

  async function change(event, disable = false) {
    event.preventDefault();
    if (!editable || (!disable && (!first || !second || first === second))) return;
    saving = true;
    try {
      const result = await save(disable ? '' : first, disable ? '' : second);
      if (result.code === 'ok') {
        apply(result);
        status = disable ? 'preview_disabled' : 'preview_enabled';
      } else status = result.code;
    } catch {
      status = 'unavailable';
    } finally {
      saving = false;
    }
  }
</script>

{#if peers.length >= 2 || saved.layout?.first}
  <details>
    <summary>{t('preview_title')}</summary>
    {#if ['preview_unsupported', 'preview_upgrade'].includes(status)}
      <p role="status">{t(status)}</p>
    {:else}
      <p>{t('preview_help')}</p>
      {#if saved.firstEdge && saved.secondEdge}
        <p class="layout-edges">
          <bdi>{peers.find(p => p.fingerprint === saved.layout?.first)?.alias ?? '—'}</bdi> · {t(edges[saved.firstEdge])}
          <span aria-hidden="true"> / </span>
          <bdi>{peers.find(p => p.fingerprint === saved.layout?.second)?.alias ?? '—'}</bdi> · {t(edges[saved.secondEdge])}
        </p>
      {/if}
      {#if !canEdit}<p>{t('preview_disconnect_first')}</p>{/if}
      <form onsubmit={change}>
        <label>{t('preview_first')}
          <select bind:value={first} disabled={!editable}>
            <option value="">{t('choose')}</option>
            {#each peers as peer (peer.fingerprint)}
              <option value={peer.fingerprint} disabled={peer.fingerprint === second}>{peer.alias}</option>
            {/each}
          </select>
        </label>
        <label>{t('preview_second')}
          <select bind:value={second} disabled={!editable}>
            <option value="">{t('choose')}</option>
            {#each peers as peer (peer.fingerprint)}
              <option value={peer.fingerprint} disabled={peer.fingerprint === first}>{peer.alias}</option>
            {/each}
          </select>
        </label>
        <button class="primary" type="submit" disabled={!editable || !first || !second || first === second}>{t('preview_enable')}</button>
        {#if saved.layout?.first}
          <button type="button" disabled={!editable} onclick={event => change(event, true)}>{t('preview_disable')}</button>
        {/if}
      </form>
      {#if codes.has(status) || status === 'preview_enabled' || status === 'preview_disabled'}<p role="status">{t(status)}</p>{/if}
    {/if}
  </details>
{/if}

<style>
  details { border: 1px solid #454a55; border-radius: 8px; padding: 10px; margin-bottom: 14px; }
  summary { cursor: pointer; font-weight: 600; }
  p { margin: 8px 0; color: var(--muted); font-size: .9em; }
  .layout-edges { overflow-wrap: anywhere; }
  form { display: flex; align-items: end; flex-wrap: wrap; gap: 8px; }
  label { flex: 1 1 120px; margin: 0; min-width: 0; }
  select { display: block; width: 100%; }
</style>
