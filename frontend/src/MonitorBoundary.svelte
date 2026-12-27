<script>
  import BoundaryHint from './BoundaryHint.svelte';
  import { getContext } from 'svelte';
  import { statusContext } from './status-hub.js';
  const statuses = getContext(statusContext);
  import { onMount } from 'svelte';
  let { bridge, edge, disabled, t, layout, peer, shortcutOnly } = $props();
  let slot = $state('disabled');
  let busy = $state(false);
  let failed = $state(false);
  const choices = { LEFT:'left', RIGHT:'right', TOP:'above', BOTTOM:'below' };
  const opposite = { LEFT:'RIGHT', RIGHT:'LEFT', TOP:'BOTTOM', BOTTOM:'TOP' };

  let tiles = $state.raw([]);
  const bounds = $derived.by(() => {
    if (tiles.length !== 2) return null;
    const x = Math.min(...tiles.map(t => t.left)), y = Math.min(...tiles.map(t => t.top));
    const width = Math.max(...tiles.map(t => t.left + t.width)) - x;
    const height = Math.max(...tiles.map(t => t.top + t.height)) - y;
    return {x,y,width,height};
  });

  onMount(() => {
    let active = true, pending = false;
    async function refresh() {
      if (pending || busy || document.hidden) return;
      pending = true;
      try {
        const next = await bridge.map(edge);
        if (active && !busy) tiles = next ?? [];
      } catch { if (active) tiles = []; }
      finally { pending=false; }
    }
    let initial = true;
    const unsubscribe = statuses.subscribe('monitor-map', {
      interval: () => 2000,
      read: () => {
        const load = initial || (document.hasFocus() && slot !== 'disabled');
        initial = false;
        if (load) return refresh();
      },
    });
    window.addEventListener('focus', refresh);
    window.addEventListener('resize', refresh);
    document.addEventListener('visibilitychange',refresh);
    return () => { active = false; unsubscribe(); window.removeEventListener('focus', refresh); window.removeEventListener('resize',refresh); document.removeEventListener('visibilitychange',refresh); };
  });
  onMount(() => {
    let active = true;
    bridge.load(edge).then(value => { if (active) slot = value; })
      .catch(() => { if (active) slot = 'unavailable'; });
    return () => { active = false; };
  });

  async function save(next) {
    if (disabled || busy || next === slot) return;
    if (next && !tiles.some(tile => tile.slot === next)) return;
    busy = true;
    try {
      failed = !await bridge.save(edge, next, tiles);
      if (!failed) slot = next;
    } catch { failed = true; }
    finally { busy = false; }
  }
</script>
{#if layout}<BoundaryHint {layout} {peer} {shortcutOnly} name {t} />{/if}
{#if slot !== 'disabled'}
  <div class="monitor-slot">
    {#if slot !== 'unavailable'}
      {#if bounds}
        <div class="screens" style:aspect-ratio={bounds.width + ' / ' + bounds.height}>
          {#each tiles as tile}
            <button type="button" disabled={disabled || busy || !tile.slot}
              aria-pressed={slot ? slot === tile.slot : tile.auto}
              style:left={100 * (tile.left - bounds.x) / bounds.width + '%'}
              style:top={100 * (tile.top - bounds.y) / bounds.height + '%'}
              style:width={100 * tile.width / bounds.width + '%'}
              style:height={100 * tile.height / bounds.height + '%'}
              onclick={() => save(tile.slot)}>
              {tile.width} × {tile.height}
              {#if tile.slot}<br />{t(choices[tile.slot])}{/if}
            </button>
          {/each}
        </div>
      {/if}
      <label>{t('monitor_label')}
        <select value={slot} disabled={disabled || busy} onchange={event => { const next = event.currentTarget.value; event.currentTarget.value = slot; void save(next); }}>
          <option disabled={!tiles.some(tile => tile.auto)} value="">{t('monitor_auto')}</option>
          {#each Object.entries(choices) as [position, key]}
            {#if position !== opposite[edge] && (tiles.some(tile => tile.slot === position) || slot === position)}<option disabled={!tiles.some(tile => tile.slot === position)} value={position}>{t(key)}</option>{/if}
          {/each}
        </select>
      </label>
      <p>{t('monitor_hint')}</p>
    {/if}
    {#if failed || slot === 'unavailable'}<p role="alert">{t('monitor_error')}</p>{/if}
  </div>
{/if}
<style>
  .screens { position:relative; width:min(100%,360px); max-height:200px; margin:0 auto 12px; }
  .screens button { position:absolute; min-height:0; min-width:0; overflow:hidden; font-size:.85em; padding:2px; }
  .screens button[aria-pressed=true] { border:2px solid var(--accent,#bb9aff); }

  .monitor-slot { border-top:1px solid var(--line); padding-top:12px; margin-top:12px; }
  label { display:flex; align-items:center; flex-wrap:wrap; gap:8px; }
  select { max-width:100%; }
  p { font-size:.9em; color:var(--muted); margin:6px 0; }
  [role="alert"] { color:#ffb3ba; }
</style>
