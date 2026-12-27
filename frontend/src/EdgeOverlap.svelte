<script>
  import BoundaryPreview from './BoundaryPreview.svelte';
  import { statusContext } from './status-hub.js';
  import { getContext, onDestroy, untrack } from 'svelte';
  import { peerOverlapSuggestion, validOverlap } from './edge-overlap.js';

  let { settingsOpen, monitorBridge, edge, peer, saved, disabled, available, t, save, setEdge } = $props();
  const directionLabels = {LEFT:'left', RIGHT:'right', TOP:'above', BOTTOM:'below'};
  const initial = untrack(() => validOverlap(saved) ? saved : { local:{start:15, end:85}, remote:{start:20, end:90} });
  let localStart = $state(initial.local.start);
  let localEnd = $state(initial.local.end);
  let remoteStart = $state(initial.remote.start);
  let remoteEnd = $state(initial.remote.end);
  const draft = $derived({local:{start:localStart, end:localEnd}, remote:{start:remoteStart, end:remoteEnd}});
  const suggestion = $derived(peerOverlapSuggestion(peer));
  const vertical = $derived(edge === 'TOP' || edge === 'BOTTOM');
  const statuses = getContext(statusContext);
  let screen = $state.raw();
  let reviewed = $state();
  let pending = $state(false);
  let active = true;
  const stale = $derived(screen?.review !== reviewed);
  async function refresh() {
    if (!active || pending) return;
    pending = true;
    try {
      const next = await monitorBridge.screen(edge);
      if (active) {
        if (screen === undefined) reviewed = next?.review;
        screen = next ?? null;
      }
    } catch { screen = { review:'' }; }
    finally { pending = false; }
  }
  onDestroy(() => { active = false; });
  $effect(() => {
    if (!settingsOpen || !available) return;
    return statuses.subscribe('boundary-screen', {
      interval: () => 2000,
      read: () => !document.hidden && refresh(),
    });
  });
  async function commit() {
    const before = draft;
    await refresh();
    if (active && !disabled && !pending && !stale && screen?.review !== '' && before === draft && validOverlap(before)) save(before);
  }
  function change(side,key,n) {
    if (disabled || !Number.isFinite(n)) return;
    const span = draft[side];
    const value = key === 'start' ? Math.max(2,Math.min(span.end-5,n)) : Math.min(98,Math.max(span.start+5,n));
    if (side === 'local') {
      if (key === 'start') localStart=value; else localEnd=value;
    } else if (key === 'start') remoteStart=value; else remoteEnd=value;
  }
  function usePeer() {
    if (suggestion?.edge !== edge) return;
    ({ start:localStart, end:localEnd } = suggestion.overlap.local);
    ({ start:remoteStart, end:remoteEnd } = suggestion.overlap.remote);
  }
</script>

<fieldset class="overlap-fields" {disabled}>
  <legend>{t('overlap_title')} <small>{t('overlap_preview')}</small></legend>
  <p>{t(vertical ? 'overlap_from_left' : 'overlap_from_top')}</p>
  {#if available}
    {#if validOverlap(draft)}
      {#if stale || !validOverlap(saved) || ['local','remote'].some(side => draft[side].start !== saved[side].start || draft[side].end !== saved[side].end)}
        <p>{t('boundary_draft')}</p>
      {/if}
      <BoundaryPreview {edge} {draft} {screen} {change} {t} />
    {/if}
    {#if screen?.review === '' || (stale && !screen)}
      <p role="alert">{t('monitor_error')}</p>
    {:else if stale}
      <p role="status">{t('preview_changed')}</p>
      <button type="button" onclick={() => reviewed=screen.review}>{t('refresh')}</button>
    {/if}
    <div class="ranges">
      <span>{t('local')}</span>
      <label>{t('overlap_start')} <input type="number" min="2" max="93" step="1" bind:value={localStart} /></label>
      <label>{t('overlap_end')} <input type="number" min="7" max="98" step="1" bind:value={localEnd} /></label>
      <span>{t('peer')}</span>
      <label>{t('overlap_start')} <input type="number" min="2" max="93" step="1" bind:value={remoteStart} /></label>
      <label>{t('overlap_end')} <input type="number" min="7" max="98" step="1" bind:value={remoteEnd} /></label>
    </div>
    {#if !validOverlap(draft)}<p role="status">{t('overlap_invalid')}</p>{/if}
  {/if}
  <div class="overlap-actions">
    {#if available}
      <button type="button" disabled={pending || stale || screen?.review === '' || !validOverlap(draft)} onclick={commit}>{t('overlap_save')}</button>
      {#if suggestion?.edge === edge}
        <button type="button" onclick={usePeer}>{t('overlap_match_peer')}</button>
      {:else if suggestion}
        <button type="button" onclick={() => setEdge(suggestion.edge)}>
          {t('overlap_set_direction').replace('{direction}', t(directionLabels[suggestion.edge]))}
        </button>
      {/if}
    {/if}
    {#if validOverlap(saved)}<button type="button" onclick={() => save(null)}>{t('overlap_full')}</button>{/if}
  </div>
</fieldset>

<style>
  .overlap-fields { margin:16px 0 0; padding:8px 0; border:0; min-width:0; }
  .overlap-fields small { color:var(--muted); margin-inline-start:4px; font-size:11px; }
  .overlap-fields p { margin:4px 0 10px; font-size:13px; }
  .ranges { display:grid; grid-template-columns:minmax(max-content, 1fr) minmax(max-content, 1fr) minmax(max-content, 1fr); gap:8px; align-items:center; font-size:13px; }
  @media(max-width:550px) { .ranges { grid-template-columns:1fr; } }
  .ranges label { display:flex; align-items:center; gap:5px; }
  .ranges input { width:4.6ch; font:inherit; color:inherit; background:#242834; border:1px solid #686f82; padding:4px; border-radius:5px; }
  .overlap-actions { display:flex; gap:8px; flex-wrap:wrap; margin-top:10px; }
  .overlap-actions button { min-height:32px; font-size:13px; padding:5px 9px; }
</style>
